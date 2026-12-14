package hooks

import (
	"database/sql"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// A project with no folder left: the command does not start in HobStack's own folder, the run fails.
func TestNoFolderFailsRun(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "made", Event: store.HookTaskCreated, Text: "made"})
	tk := e.task(t, e.lead.ID)
	db, err := sql.Open("sqlite", "file:"+e.dbPath+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`DELETE FROM project_folders WHERE project_id = ?`, e.project.ID); err != nil {
		t.Fatal(err)
	}

	e.m.Event(tk, store.HookTaskCreated)
	e.finished(t)
	e.noStart(t)
	runs := e.runs(t, tk.ID)
	if len(runs) != 1 || runs[0].Status != store.HookStatusFailed ||
		!strings.Contains(runs[0].Output, "could not start: project folder not found") {
		t.Fatalf("runs: %+v", runs)
	}
}

// The task left the column (a save that bypasses the hooks) while the before-move command ran:
// the entered-column hooks and the instruction notes of the old target do not fire.
func TestEnteredColumnSkippedWhenTaskLeft(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "gate", Event: store.HookBeforeMove, Text: "gate"})
	e.rule(t, store.Hook{Name: "remind", Event: store.HookBeforeMove, Action: store.HookActionInstruction, Text: "update the changelog"})
	e.rule(t, store.Hook{Name: "enter", Event: store.HookEnteredColumn, Column: "in_progress", Text: "enter.sh"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "queued", "in_progress")
	p := e.next(t)
	// Stop team's requeue: straight to the store, no Moved
	got, _ := e.st.GetTask(tk.ID)
	got.Status = store.StatusQueued
	if err := e.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	p.done <- 0
	e.kick(t)
	e.finished(t)
	e.noStart(t)
	if notes := e.drainNotes(); len(notes) != 0 {
		t.Fatalf("notes after the task left: %+v", notes)
	}

	// Still in the column: they fire as before.
	e.moved(t, got, "queued", "in_progress")
	p = e.next(t)
	p.done <- 0
	e.kick(t)
	if enter := e.next(t); enter.command != "enter.sh" {
		t.Fatalf("entered-column command: %q", enter.command)
	}
	if notes := e.drainNotes(); len(notes) != 1 {
		t.Fatalf("notes: %+v", notes)
	}
}
