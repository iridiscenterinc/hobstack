package team

import (
	"errors"
	"strings"
	"testing"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// A reply keeps the quoted message's id and excerpt, and the agent's turn shows the excerpt above the text.
func TestUserReplyQuotesInTheTurn(t *testing.T) {
	f := setup(t)
	if _, err := f.tm.UserMessage(f.lead.ID, "plan the sprint", nil); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	run1 := f.fs.last(t, f.lead)
	f.fs.finish(run1.ID, runner.Outcome{Status: "done", SessionID: "s-lead", Result: "ok"})
	said := store.Message{ProjectID: f.lead.ProjectID, AgentID: f.lead.ID, Kind: store.KindMsg, Author: f.lead.Name,
		Text: "Option A: ship Friday.\nOption B: ship Monday."}
	if err := f.st.AddMessage(&said); err != nil {
		t.Fatal(err)
	}

	m, err := f.tm.UserReply(f.lead.ID, "go with B", nil, said.ID)
	if err != nil {
		t.Fatal(err)
	}
	if m.ReplyToID == nil || *m.ReplyToID != said.ID || m.ReplyQuote != said.Text {
		t.Fatalf("reply: %+v", m)
	}
	mustReconcile(t, f)
	got := turn(f.fs.last(t, f.lead))
	want := "User, replying to this earlier message of the chat:\n> Option A: ship Friday.\n> Option B: ship Monday.\ngo with B"
	if !strings.Contains(got, want) {
		t.Fatalf("turn without the quote:\n%s", got)
	}

	// another agent's message, or an event row, cannot be quoted
	other := store.Message{ProjectID: f.rook.ProjectID, AgentID: f.rook.ID, Kind: store.KindMsg, Author: f.rook.Name, Text: "hi"}
	event := store.Message{ProjectID: f.lead.ProjectID, AgentID: f.lead.ID, Kind: store.KindEvent, Author: "HobStack", Text: "created T-1"}
	for _, q := range []*store.Message{&other, &event} {
		if err := f.st.AddMessage(q); err != nil {
			t.Fatal(err)
		}
		if _, err := f.tm.UserReply(f.lead.ID, "x", nil, q.ID); !errors.Is(err, ErrReplyTarget) {
			t.Fatalf("quoting %+v: %v", q, err)
		}
	}
	if _, err := f.tm.UserReply(f.lead.ID, "x", nil, 99999); !errors.Is(err, ErrReplyTarget) {
		t.Fatalf("missing message: %v", err)
	}
}
