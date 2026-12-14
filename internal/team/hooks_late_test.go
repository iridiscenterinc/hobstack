package team

import (
	"strings"
	"testing"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// While a task held at its start waits for its hook, its agent takes no other queued task; after the
// release the late task runs first, the other one after it.
func TestLateStartReservesAgent(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	late := f.task(t, "Alpha late", f.rook, store.StatusQueued)
	next := f.task(t, "Beta next", f.rook, store.StatusQueued)
	s.holdAll = true
	n := f.fs.count()
	mustReconcile(t, f)
	s.holdAll = false
	if f.fs.count() != n {
		t.Fatalf("a run started during the hold: %s", turn(f.fs.last(t, f.rook)))
	}
	mustReconcile(t, f) // every Kick during the hold
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatalf("the agent took another task during the hold: %s", turn(f.fs.last(t, f.rook)))
	}
	if got, _ := f.st.GetTask(next.ID); got.Status != store.StatusQueued {
		t.Fatalf("the other task: %s", got.Status)
	}

	s.release(late.ID)
	mustReconcile(t, f)
	if f.fs.count() != n+1 {
		t.Fatalf("runs %d, want %d", f.fs.count(), n+1)
	}
	run := f.fs.last(t, f.rook)
	if !strings.Contains(turn(run), "Alpha late") {
		t.Fatalf("the late task did not run first: %s", turn(run))
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	mustReconcile(t, f)
	if run := f.fs.last(t, f.rook); !strings.Contains(turn(run), "Beta next") {
		t.Fatalf("the other task did not run after: %s", turn(run))
	}
}

// Stop on a task held at its start: it goes back to Queued, stopped, and no run starts after.
func TestStopLateStartTask(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	task := f.task(t, "Alpha late", f.rook, store.StatusQueued)
	s.holdAll = true
	n := f.fs.count()
	mustReconcile(t, f)
	s.holdAll = false
	if got, _ := f.st.GetTask(task.ID); got.Status != store.StatusInProgress {
		t.Fatalf("status %s", got.Status)
	}
	if err := f.tm.StopTask(task.ID); err != nil {
		t.Fatalf("StopTask: %v", err)
	}
	got, _ := f.st.GetTask(task.ID)
	if got.Status != store.StatusQueued || !got.Stopped {
		t.Fatalf("after Stop: %s stopped=%v", got.Status, got.Stopped)
	}
	f.tm.mu.Lock()
	_, kept := f.tm.lateStart[task.ID]
	f.tm.mu.Unlock()
	if kept {
		t.Fatal("the late start is kept")
	}
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a run started on the stopped task")
	}
	if err := f.tm.ResumeTask(task.ID); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if f.fs.count() != n+1 {
		t.Fatal("no run after Resume")
	}
}
