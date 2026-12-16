package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"
	"unicode/utf8"

	"hobstack/internal/appprefs"
	"hobstack/internal/assistant"
	"hobstack/internal/models"
)

// maxAssistantText: the longest message the user can send to the assistant.
const maxAssistantText = 8000

// assistantMessagesShown: how many messages GET /api/assistant returns (the last ones since "New chat").
const assistantMessagesShown = 200

// SetAssistant enables the assistant routes.
func (s *Server) SetAssistant(m *assistant.Manager) { s.assistant = m }

func (s *Server) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/assistant", s.getAssistant)
	mux.HandleFunc("POST /api/assistant/messages", s.postAssistantMessage)
	mux.HandleFunc("POST /api/assistant/stop", s.stopAssistant)
	mux.HandleFunc("POST /api/assistant/new-chat", s.assistantNewChat)
	mux.HandleFunc("PUT /api/assistant/settings", s.putAssistantSettings)
}

// assistantReady answers 503 and returns false when SetAssistant was not called.
func (s *Server) assistantReady(w http.ResponseWriter) bool {
	if s.assistant == nil {
		writeErr(w, http.StatusServiceUnavailable, "the assistant is not available")
		return false
	}
	return true
}

// assistantPrefs: the saved assistant block (the zero value when nothing was chosen yet).
func (s *Server) assistantPrefs() appprefs.Assistant {
	if s.app == nil {
		return appprefs.Assistant{}
	}
	if a := appprefs.Load(s.app.root).Assistant; a != nil {
		return *a
	}
	return appprefs.Assistant{}
}

// getAssistant: GET /api/assistant -> {status, mode, prefs, spend, messages}.
func (s *Server) getAssistant(w http.ResponseWriter, r *http.Request) {
	if !s.assistantReady(w) {
		return
	}
	state, err := s.st.AssistantState()
	if err != nil {
		fail(w, err)
		return
	}
	msgs, err := s.st.AssistantMessages(state.ChatFrom, assistantMessagesShown)
	if err != nil {
		fail(w, err)
		return
	}
	prefs := s.assistantPrefs()
	st := s.assistant.Status()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": st,
		"mode":   st.Mode,
		"prefs":  prefs,
		"spend": map[string]any{
			"month": state.SpendMonth, "monthUsd": state.SpendMonthUSD, "totalUsd": state.SpendTotalUSD,
		},
		"messages": msgs,
	})
}

// postAssistantMessage: POST /api/assistant/messages {text, page} -> {message: the saved row, status}. The status is
// read after Send, so a run that could not start answers working false with its error (the "status" event went
// out before this answer, and the page must not overwrite it with a guess).
func (s *Server) postAssistantMessage(w http.ResponseWriter, r *http.Request) {
	if !s.assistantReady(w) {
		return
	}
	var in struct {
		Text string         `json:"text"`
		Page assistant.Page `json:"page"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		fail(w, badRequest("write a message"))
		return
	}
	if utf8.RuneCountInString(text) > maxAssistantText {
		fail(w, badRequest("the message is too long (8000 characters at most)"))
		return
	}
	msg, err := s.assistant.Send(text, in.Page)
	if errors.Is(err, assistant.ErrClosed) {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": msg, "status": s.assistant.Status()})
}

func (s *Server) stopAssistant(w http.ResponseWriter, r *http.Request) {
	if !s.assistantReady(w) {
		return
	}
	if err := s.assistant.Stop(); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// assistantNewChat: POST /api/assistant/new-chat; 409 while a run works.
func (s *Server) assistantNewChat(w http.ResponseWriter, r *http.Request) {
	if !s.assistantReady(w) {
		return
	}
	if err := s.assistant.NewChat(); errors.Is(err, assistant.ErrWorking) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// putAssistantSettings: PUT /api/assistant/settings {mode?, model?, effort?, accountId?, hidden?, contextLimit?}. Only the
// given fields change; every other field of app.json stays as it was.
func (s *Server) putAssistantSettings(w http.ResponseWriter, r *http.Request) {
	if !s.assistantReady(w) {
		return
	}
	if s.app == nil {
		writeErr(w, http.StatusServiceUnavailable, "not available")
		return
	}
	var in struct {
		Mode      *string `json:"mode"`
		Model     *string `json:"model"`
		Effort    *string `json:"effort"`
		AccountID *int64  `json:"accountId"`
		Hidden    *bool   `json:"hidden"`
		// -1 = never, 0 = the default (50K), else 10000..1000000 tokens
		ContextLimit *int64 `json:"contextLimit"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if in.Mode != nil {
		if err := (&appprefs.Assistant{Mode: *in.Mode}).Clean(); err != nil {
			fail(w, badRequest(err.Error()))
			return
		}
	}
	if in.ContextLimit != nil {
		if err := (&appprefs.Assistant{ContextLimit: *in.ContextLimit}).Clean(); err != nil {
			fail(w, badRequest(err.Error()))
			return
		}
	}
	if in.Model != nil && *in.Model != "" && !models.Valid(*in.Model) {
		fail(w, badRequest("unknown model"))
		return
	}
	if in.Effort != nil && *in.Effort != "" && !models.ValidEffort(*in.Effort) {
		fail(w, badRequest("unknown effort"))
		return
	}
	if in.AccountID != nil && *in.AccountID != 0 {
		if _, err := s.st.Account(*in.AccountID); err != nil {
			fail(w, badRequest("that Claude account does not exist"))
			return
		}
	}
	var out appprefs.Assistant
	err := appprefs.Update(s.app.root, func(p *appprefs.Prefs) {
		a := appprefs.Assistant{}
		if p.Assistant != nil {
			a = *p.Assistant
		}
		if in.Mode != nil {
			a.Mode = *in.Mode
		}
		if in.Model != nil {
			a.Model = *in.Model
		}
		if in.Effort != nil {
			a.Effort = *in.Effort
		}
		if in.AccountID != nil {
			a.AccountID = *in.AccountID
		}
		if in.Hidden != nil {
			a.Hidden = *in.Hidden
		}
		if in.ContextLimit != nil {
			a.ContextLimit = *in.ContextLimit
		}
		p.Assistant = &a
		out = a
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.assistant.SettingsChanged(out) // the other open pages follow (mode, the floating button)
	writeJSON(w, http.StatusOK, out)
}

// InternalGet runs a GET on the app's own routes without the network (the assistant's api_get tool). It gives up
// after 10 s, so a streaming route can never hold a tool call.
func (s *Server) InternalGet(path string) (int, []byte) {
	if s.handler == nil {
		return http.StatusServiceUnavailable, []byte(`{"error":"not ready"}`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return http.StatusBadRequest, []byte(`{"error":"bad path"}`)
	}
	req.Host = "127.0.0.1"
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}
