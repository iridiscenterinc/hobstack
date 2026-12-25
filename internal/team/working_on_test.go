package team

import (
	"testing"
	"time"
)

func TestWorkingOn(t *testing.T) {
	f := setup(t)
	if f.tm.WorkingOn(5, f.rook.ID) {
		t.Fatal("nobody is working")
	}
	f.tm.mu.Lock()
	f.tm.active[f.rook.ID] = activeRun{runID: "r1", taskID: 5}
	f.tm.active[f.vera.ID] = activeRun{runID: "r2"} // run without a task
	f.tm.mu.Unlock()
	if !f.tm.WorkingOn(5, f.rook.ID) {
		t.Fatal("rook is working on 5")
	}
	if f.tm.WorkingOn(5, f.vera.ID) {
		t.Fatal("vera is not assigned / not working on 5")
	}
	if f.tm.WorkingOn(0, f.rook.ID) {
		t.Fatal("task 0 does not exist")
	}
	if f.tm.WorkingOn(6, f.rook.ID) {
		t.Fatal("another task")
	}
}

func TestActiveRuns(t *testing.T) {
	f := setup(t)
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	f.tm.mu.Lock()
	f.tm.active[f.rook.ID] = activeRun{runID: "r1", projectID: f.p.ID, taskID: 5, started: at}
	f.tm.active[f.vera.ID] = activeRun{runID: "r2", projectID: f.p.ID, cardID: 7, started: at.Add(time.Minute)}
	f.tm.active[999] = activeRun{runID: "r3", projectID: f.p.ID + 1}
	f.tm.mu.Unlock()
	runs := f.tm.ActiveRuns(f.p.ID)
	if len(runs) != 2 || runs[0].AgentID != f.rook.ID || runs[0].TaskID != 5 || !runs[0].Since.Equal(at) ||
		runs[1].AgentID != f.vera.ID || runs[1].CardID != 7 {
		t.Fatalf("%+v", runs)
	}
}
