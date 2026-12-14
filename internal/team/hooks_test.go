package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// sink records what the Team tells the hooks.
type sink struct {
	moves []string // "<task id>:<from>><to>"
}

func (s *sink) Moved(task store.Task, from, to string) {
	s.moves = append(s.moves, itoa(task.ID)+":"+from+">"+to)
}
func (s *sink) Event(store.Task, string) {}
func (s *sink) Held(int64) bool          { return false }

// wantMoves checks the recorded moves and clears them.
func wantMoves(t *testing.T, s *sink, what string, want ...string) {
	t.Helper()
	got := s.moves
	s.moves = nil
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s: moves %v, want %v", what, got, want)
	}
}

func TestSaveTaskReportsColumnChanges(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	stages, err := f.st.SaveStages(f.p.ID, []store.Stage{
		{Name: "Build", Kind: store.KindWork, AgentIDs: []int64{f.rook.ID}},
		{Name: "QA", Kind: store.KindCheck, AgentIDs: []int64{f.vera.ID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	build, qa := "stage:"+itoa(stages[0].ID), "stage:"+itoa(stages[1].ID)

	// Drag Queued -> stage
	task := f.task(t, "Page", f.rook, store.StatusQueued)
	id := itoa(task.ID)
	if err := f.tm.MoveTask(task.ID, build, ""); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "queued -> stage", id+":queued>"+build)

	// Stage -> stage
	if err := f.tm.MoveTask(task.ID, qa, ""); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "stage -> stage", id+":"+build+">"+qa)

	// report_done: In progress -> Review (a direct store save is not seen by the hooks)
	got, _ := f.st.GetTask(task.ID)
	got.Status = store.StatusInProgress
	if err := f.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tm.ReportDone(f.workerCaller(f.vera, task.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.st.GetTask(task.ID)
	if got.Status != store.StatusReview {
		t.Fatalf("status %s, want review", got.Status)
	}
	wantMoves(t, s, "report_done", id+":stage:"+itoa(stages[1].ID)+">review")

	// Saves that keep the column: review -> blocked and a result edit
	f.tm.work.Lock()
	got.Status = store.StatusBlocked
	err = f.tm.saveTask(&got)
	got.Result = "edited"
	err2 := f.tm.saveTask(&got)
	f.tm.work.Unlock()
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	wantMoves(t, s, "review -> blocked, result edit")

	// User Accept -> Done
	if err := f.tm.MoveTask(task.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "accept", id+":review>done")

	// Reopen Done -> Queued
	if err := f.tm.MoveTask(task.ID, "queued", "again"); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "reopen", id+":done>queued")

	// Send back from Review -> stage
	rv := f.task(t, "Check me", f.rook, store.StatusReview)
	if err := f.tm.MoveTask(rv.ID, build, "fix it"); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "send back to stage", itoa(rv.ID)+":review>"+build)

	// Send back from Review -> Queued
	rv2 := f.task(t, "Check me too", f.rook, store.StatusReview)
	if err := f.tm.MoveTask(rv2.ID, "queued", "fix it"); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "send back", itoa(rv2.ID)+":review>queued")

	// Stop and Resume stay in Queued: no move
	q := f.task(t, "Stoppable", f.rook, store.StatusQueued)
	if err := f.tm.StopTask(q.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.ResumeTask(q.ID); err != nil {
		t.Fatal(err)
	}
	wantMoves(t, s, "stop / resume")
}

// Every task save in the team package goes through saveTask, or the hooks miss moves.
func TestNoSaveTaskBypass(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || name == "hooks.go" {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "t.st.SaveTask(") {
			t.Errorf("%s calls t.st.SaveTask; use t.saveTask", name)
		}
	}
}
