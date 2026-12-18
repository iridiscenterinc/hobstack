package store

import (
	"strings"
	"testing"
)

func TestQuoteOf(t *testing.T) {
	if got := QuoteOf("  short text \n"); got != "short text" {
		t.Errorf("short: %q", got)
	}
	long := strings.Repeat("word ", 200) // 1000 characters
	got := QuoteOf(long)
	if r := []rune(got); len(r) > MaxReplyQuote+1 || !strings.HasSuffix(got, "word…") {
		t.Errorf("long: %d runes, %q", len(r), got[len(got)-20:])
	}
}

// A reply's id and excerpt are saved and read back.
func TestReplyFieldsRoundTrip(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	first := Message{ProjectID: p.ID, AgentID: lead.ID, Kind: KindMsg, Author: lead.Name, Text: "A or B?"}
	if err := s.AddMessage(&first); err != nil {
		t.Fatal(err)
	}
	reply := Message{ProjectID: p.ID, AgentID: lead.ID, Kind: KindMsg, Author: AuthorUser, Text: "B", ReplyToID: &first.ID, ReplyQuote: "A or B?"}
	if err := s.AddMessage(&reply); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetMessage(reply.ID)
	if err != nil || got.ReplyToID == nil || *got.ReplyToID != first.ID || got.ReplyQuote != "A or B?" {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := s.GetMessage(first.ID); got.ReplyToID != nil || got.ReplyQuote != "" {
		t.Fatalf("not a reply: %+v", got)
	}
	if _, err := s.GetMessage(12345); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
}
