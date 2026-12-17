package team

import (
	"errors"
	"sync"
	"testing"

	"hobstack/internal/moderator"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// stoppingModerator is a fakeModerator that also records Stop, like moderator.Manager.
type stoppingModerator struct {
	fakeModerator
	smu     sync.Mutex
	stopped []int64
}

func (m *stoppingModerator) Start(in moderator.Input) error { return m.fakeModerator.Start(in) }

func (m *stoppingModerator) Stop(moderationID int64) error {
	m.smu.Lock()
	m.stopped = append(m.stopped, moderationID)
	m.smu.Unlock()
	return nil
}

// Delete on a topic stops its running card, its running moderation, and removes it; the run that ends afterwards
// changes nothing and the agent is free again.
func TestDeleteTopicStopsItsWork(t *testing.T) {
	f := setup(t)
	fm := &stoppingModerator{fakeModerator: fakeModerator{st: f.st}}
	f.tm.SetModerator(fm)
	tp := topicWith(t, f, f.rook)
	card := roundFor(t, f, tp, f.rook)
	mustReconcile(t, f)
	run := f.fs.last(t, f.rook)
	// a running moderation on an earlier round of the same topic
	m, err := f.st.AddModeration(tp.ID, card.RoundID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetModerationState(m.ID, "running", "mod-run", ""); err != nil {
		t.Fatal(err)
	}

	pid, err := f.tm.DeleteTopic(tp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pid != f.p.ID {
		t.Fatalf("project = %d", pid)
	}
	if len(f.fs.stopped) != 1 || f.fs.stopped[0] != run.ID {
		t.Fatalf("card run not stopped: %v", f.fs.stopped)
	}
	if len(fm.stopped) != 1 || fm.stopped[0] != m.ID {
		t.Fatalf("moderation not stopped: %v", fm.stopped)
	}
	if _, err := f.st.GetTopic(tp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("topic still there: %v", err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunStopped})
	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a run started for the deleted topic")
	}
	if _, err := f.tm.DeleteTopic(tp.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete = %v", err)
	}
}
