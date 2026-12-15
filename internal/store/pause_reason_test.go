package store

import "testing"

// A pause by HobStack keeps its reason until the next SetPaused (Start team or Stop team).
func TestPauseReason(t *testing.T) {
	s := newStore(t)
	p, _ := newProject(t, s)
	if err := s.PauseWithReason(p.ID, "Cannot start Carmen: the folder api (/x) does not exist"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetProject(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Paused || got.PauseReason != "Cannot start Carmen: the folder api (/x) does not exist" {
		t.Fatalf("after PauseWithReason: paused=%v reason=%q", got.Paused, got.PauseReason)
	}
	if err := s.SetPaused(p.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.GetProject(p.ID); got.Paused || got.PauseReason != "" {
		t.Fatalf("after Start team: paused=%v reason=%q", got.Paused, got.PauseReason)
	}
}
