package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// An agent's command hook waits in Needs you (board + bell); Approve makes the rule, Decline drops it.
func TestHookRequestsAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	lead := e.root(t, p.ID)
	add := func(name string) int64 {
		r := store.HookRequest{ProjectID: p.ID, AgentID: lead.ID, Hook: store.Hook{Name: name, Event: "PostToolUse", Matcher: "Edit",
			Action: "command", Text: "npm run lint", Enabled: true}}
		if err := e.st.AddHookRequest(&r); err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	first, second := add("Lint"), add("Format")

	// the bell and the board count them
	n, s := e.needs(t)
	if n.Total != 2 || !strings.Contains(s, `"hookRequests":[{"id":`) || !strings.Contains(s, `"text":"npm run lint"`) {
		t.Fatalf("%s", s)
	}
	_, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	var d struct {
		HookRequests []hookRequestView `json:"hookRequests"`
		HookCount    int               `json:"-"`
	}
	json.Unmarshal(raw, &d)
	if len(d.HookRequests) != 2 || d.HookRequests[0].AgentName == "" || d.HookRequests[0].HookID != nil {
		t.Fatalf("%s", raw)
	}

	code, raw := e.do(t, "POST", "/api/hook-requests/"+itoa(first)+"/approve", nil)
	var h store.Hook
	json.Unmarshal(raw, &h)
	if code != http.StatusOK || h.ID == 0 || h.CreatedBy == nil || *h.CreatedBy != lead.ID {
		t.Fatalf("approve: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", "/api/hook-requests/"+itoa(first)+"/approve", nil); code != http.StatusConflict {
		t.Fatalf("second approve: %d", code)
	}
	if code, raw := e.do(t, "POST", "/api/hook-requests/"+itoa(second)+"/decline", nil); code != http.StatusNoContent {
		t.Fatalf("decline: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", "/api/hook-requests/"+itoa(second)+"/decline", nil); code != http.StatusConflict {
		t.Fatalf("second decline: %d", code)
	}
	if list, _ := e.st.ListHooks(p.ID); len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	if n, _ := e.needs(t); n.Total != 0 {
		t.Fatal("nothing left waiting")
	}

	// a request whose rule became invalid (the limit) is a 400 and stays open
	for i := 0; i < store.MaxHooks-1; i++ {
		x := store.Hook{ProjectID: p.ID, Name: "r", Event: "Stop", Action: "command", Text: "ls", Enabled: true}
		e.st.CreateHook(&x)
	}
	id := add("Over")
	if code, raw := e.do(t, "POST", "/api/hook-requests/"+itoa(id)+"/approve", nil); code != http.StatusBadRequest || !strings.Contains(string(raw), "50") {
		t.Fatalf("full: %d %s", code, raw)
	}
}
