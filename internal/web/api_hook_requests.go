package web

import (
	"errors"
	"net/http"
	"time"

	"hobstack/internal/store"
	"hobstack/internal/team"
)

// The agents' command hooks (create_hook / update_hook), in "Needs you": the user sees the exact command and
// approves or declines it. Even with Full autonomy.

type hookRequestView struct {
	ID        int64     `json:"id"`
	AgentID   int64     `json:"agentId"`
	AgentName string    `json:"agentName"`
	HookID    *int64    `json:"hookId"` // the rule it changes; nil = a new rule
	Name      string    `json:"name"`
	Event     string    `json:"event"`
	Matcher   string    `json:"matcher"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Column    string    `json:"column"`
	Action    string    `json:"action"`
	Text      string    `json:"text"`
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"createdAt"`
}

func (s *Server) hookRequestViews(projectID int64, agents []store.Agent) ([]hookRequestView, error) {
	reqs, err := s.st.ListOpenHookRequests(projectID)
	if err != nil {
		return nil, err
	}
	out := make([]hookRequestView, 0, len(reqs))
	for _, r := range reqs {
		h := r.Hook
		v := hookRequestView{ID: r.ID, AgentID: r.AgentID, Name: h.Name, Event: h.Event, Matcher: h.Matcher, From: h.FromCol,
			To: h.ToCol, Column: h.Column, Action: h.Action, Text: h.Text, Enabled: h.Enabled, CreatedAt: r.CreatedAt}
		if h.ID != 0 {
			id := h.ID
			v.HookID = &id
		}
		if a, ok := store.FindAgent(agents, r.AgentID); ok {
			v.AgentName = a.Name
		}
		out = append(out, v)
	}
	return out, nil
}

// POST /api/hook-requests/{id}/approve
func (s *Server) approveHookRequest(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	h, err := s.team.ApproveHookRequest(id)
	var he *team.HookRequestError
	switch {
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, "this request was already decided")
	case errors.As(err, &he) && he.Conflict:
		writeErr(w, http.StatusConflict, he.Msg)
	case errors.As(err, &he):
		writeErr(w, http.StatusBadRequest, he.Msg)
	case err != nil:
		fail(w, err)
	default:
		writeJSON(w, http.StatusOK, h)
	}
}

// POST /api/hook-requests/{id}/decline
func (s *Server) declineHookRequest(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.team.DeclineHookRequest(id); errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "this request was already decided")
		return
	} else if err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
