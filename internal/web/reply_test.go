package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"hobstack/internal/store"
)

// POST /api/agents/{id}/messages takes replyTo: the reply comes back with the quote; a message of another chat is a 400.
func TestMessageReplyAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	lead := e.root(t, p.ID)
	rook := e.addWorker(t, p.ID, "Rook")
	said := store.Message{ProjectID: p.ID, AgentID: lead.ID, Kind: store.KindMsg, Author: lead.Name, Text: "A or B?"}
	other := store.Message{ProjectID: p.ID, AgentID: rook.ID, Kind: store.KindMsg, Author: rook.Name, Text: "hi"}
	for _, m := range []*store.Message{&said, &other} {
		if err := e.st.AddMessage(m); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/agents/" + itoa(lead.ID) + "/messages"
	code, raw := e.do(t, "POST", path, map[string]any{"text": "B", "replyTo": said.ID})
	if code != http.StatusCreated {
		t.Fatalf("reply: %d %s", code, raw)
	}
	var m store.Message
	if err := json.Unmarshal(raw, &m); err != nil || m.ReplyToID == nil || *m.ReplyToID != said.ID || m.ReplyQuote != "A or B?" {
		t.Fatalf("reply: %s %v", raw, err)
	}
	if code, raw := e.do(t, "POST", path, map[string]any{"text": "B", "replyTo": other.ID}); code != http.StatusBadRequest {
		t.Fatalf("another chat's message: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", path, map[string]any{"text": "plain"}); code != http.StatusCreated {
		t.Fatalf("plain message: %d", code)
	}
}
