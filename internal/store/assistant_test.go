package store

import (
	"testing"
	"time"
)

func TestAssistantMessagesRoundTrip(t *testing.T) {
	s := newStore(t)
	in := []AssistantMessage{
		{Role: "user", Text: "hello", Page: `{"route":"#/"}`},
		{Role: "assistant", Text: "hi", RunID: "r1"},
		{Role: "event", Text: "Created project"},
	}
	for i := range in {
		if err := s.AddAssistantMessage(&in[i]); err != nil {
			t.Fatal(err)
		}
		if in[i].ID == 0 || in[i].CreatedAt.IsZero() {
			t.Fatalf("ID / CreatedAt not set: %+v", in[i])
		}
	}
	got, err := s.AssistantMessages(0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Text != "hello" || got[2].Role != "event" {
		t.Fatalf("order: %+v", got)
	}
	if got[0].Page != `{"route":"#/"}` || got[1].RunID != "r1" {
		t.Fatalf("fields lost: %+v", got)
	}
	// limit keeps the newest rows, still oldest first
	got, _ = s.AssistantMessages(0, 2)
	if len(got) != 2 || got[0].Text != "hi" || got[1].Text != "Created project" {
		t.Fatalf("limit: %+v", got)
	}
}

func TestAssistantNewChatHidesOld(t *testing.T) {
	s := newStore(t)
	var last int64
	for _, txt := range []string{"a", "b"} {
		m := AssistantMessage{Role: "user", Text: txt}
		if err := s.AddAssistantMessage(&m); err != nil {
			t.Fatal(err)
		}
		last = m.ID
	}
	if err := s.SetAssistantSession("sess-1", "hash"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAssistantContext(42000); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.AssistantState(); st.ContextTokens != 42000 {
		t.Fatalf("context = %d, want 42000", st.ContextTokens)
	}
	if err := s.AssistantNewChat(); err != nil {
		t.Fatal(err)
	}
	m := AssistantMessage{Role: "user", Text: "c"}
	if err := s.AddAssistantMessage(&m); err != nil {
		t.Fatal(err)
	}
	st, err := s.AssistantState()
	if err != nil {
		t.Fatal(err)
	}
	if st.ChatFrom <= last || st.SessionID != "" || st.ContextTokens != 0 {
		t.Fatalf("state: %+v (last old id %d)", st, last)
	}
	got, _ := s.AssistantMessages(st.ChatFrom, 50)
	if len(got) != 1 || got[0].Text != "c" {
		t.Fatalf("visible: %+v", got)
	}
}

func TestAssistantSpendRollsMonth(t *testing.T) {
	s := newStore(t)
	at := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		usd float64
		t   time.Time
	}{{0.5, at(2026, 12, 30)}, {0.25, at(2026, 12, 31)}} {
		if err := s.AddAssistantSpend(c.usd, c.t); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := s.AssistantState()
	if st.SpendMonth != "2026-12" || st.SpendMonthUSD != 0.75 || st.SpendTotalUSD != 0.75 {
		t.Fatalf("december: %+v", st)
	}
	if err := s.AddAssistantSpend(1.0, at(2027, 1, 2)); err != nil {
		t.Fatal(err)
	}
	st, _ = s.AssistantState()
	if st.SpendMonth != "2027-01" || st.SpendMonthUSD != 1.0 || st.SpendTotalUSD != 1.75 {
		t.Fatalf("january: %+v", st)
	}
}

func TestFailedRuns(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	other := newAgent(t, s, p.ID, "Helper", &lead.ID)
	p2, lead2 := newProject(t, s)
	_ = p2
	mk := func(id string, agent int64, status string) {
		t.Helper()
		if err := s.CreateRun(&Run{ID: id, AgentID: agent}); err != nil {
			t.Fatal(err)
		}
		if err := s.FinishRun(id, status, 0, "boom "+id); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond) // distinct started_at
	}
	mk("ok", lead.ID, RunDone)
	mk("f1", lead.ID, RunFailed)
	mk("f2", other.ID, RunFailed)
	mk("elsewhere", lead2.ID, RunFailed)
	got, err := s.FailedRuns(p.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "f2" || got[1].ID != "f1" || got[0].Error != "boom f2" {
		t.Fatalf("%+v", got)
	}
	if got, _ = s.FailedRuns(p.ID, 1); len(got) != 1 || got[0].ID != "f2" {
		t.Fatalf("limit: %+v", got)
	}
}
