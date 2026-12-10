package store

import "testing"

func TestNotesRun(t *testing.T) {
	s := newStore(t)
	p, _ := newProject(t, s)
	r, err := s.GetNotesRun(p.ID)
	if err != nil || r.RanAt != nil || r.Added != 0 {
		t.Fatalf("empty: %+v %v", r, err)
	}
	if err := s.RecordNotesRun(p.ID, NotesRun{Model: "sonnet", CostUSD: 0.5, Added: 3, Updated: 2, Forgotten: 1}); err != nil {
		t.Fatal(err)
	}
	r, err = s.GetNotesRun(p.ID)
	if err != nil || r.RanAt == nil || r.Model != "sonnet" || r.CostUSD != 0.5 || r.Added != 3 || r.Updated != 2 || r.Forgotten != 1 || r.LastError != "" {
		t.Fatalf("got %+v %v", r, err)
	}
	if err := s.RecordNotesRun(p.ID, NotesRun{Model: "sonnet", LastError: "boom"}); err != nil {
		t.Fatal(err)
	}
	r, _ = s.GetNotesRun(p.ID)
	if r.LastError != "boom" || r.Added != 0 {
		t.Fatalf("replaced: %+v", r)
	}
}
