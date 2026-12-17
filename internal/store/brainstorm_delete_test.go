package store

import (
	"errors"
	"testing"
)

func TestDeleteTopic(t *testing.T) {
	s, tp, r, cards := debateSetup(t)
	other := newTopic(t, s, tp.ProjectID, "Other", tp.Participants...)
	if _, err := s.AddModeration(tp.ID, r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteTopic(tp.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTopic(tp.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("topic still there: %v", err)
	}
	// the rounds, cards and moderations go with it (ON DELETE CASCADE)
	if _, err := s.GetCard(cards[0].ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("card still there: %v", err)
	}
	if ms, _ := s.TopicModerations(tp.ID); len(ms) != 0 {
		t.Fatalf("moderations = %+v", ms)
	}
	if _, err := s.GetTopic(other.ID); err != nil {
		t.Fatalf("other topic: %v", err)
	}
	if err := s.DeleteTopic(tp.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}
