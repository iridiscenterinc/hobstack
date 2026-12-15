package team

import (
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// codeChange records an Edit of path on the task (as a finished run would).
func codeChange(t *testing.T, f *fixture, taskID int64, path string) {
	t.Helper()
	if err := f.st.AddTaskChanges([]store.TaskChange{{TaskID: taskID, RunID: "r", Kind: "edit", Tool: "Edit", Path: path}}); err != nil {
		t.Fatal(err)
	}
}

// ownRootTaskOf: a task the root started on its own (no creator, not from the board, outside stages).
func ownRootTaskOf(t *testing.T, f *fixture, a store.Agent) store.Task {
	t.Helper()
	task := store.Task{ProjectID: f.p.ID, Title: "Prepare T-9", AssigneeID: a.ID}
	if err := f.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	return task
}

// B: a root's own task whose sub-task changed code is not accepted automatically: the user reviews it.
func TestOwnRootTaskWithCodeGoesToUser(t *testing.T) {
	f := setup(t)
	task := ownRootTaskOf(t, f, f.lead)
	sub := store.Task{ProjectID: f.p.ID, Title: "Permissions", AssigneeID: f.rook.ID, CreatorID: &f.lead.ID, ParentTaskID: &task.ID}
	if err := f.st.CreateTask(&sub); err != nil {
		t.Fatal(err)
	}
	sub.Status = store.StatusDone // created Queued: finished by Rook and accepted by the lead
	if err := f.st.SaveTask(&sub); err != nil {
		t.Fatal(err)
	}
	codeChange(t, f, sub.ID, "/p/app/Http/Controllers/OohController.php")
	mustReconcile(t, f)
	f.fs.finish(f.fs.last(t, f.lead).ID, runner.Outcome{Status: store.RunDone, Result: "all done"})
	got := f.wantStatus(t, task.Number, store.StatusReview)
	if !got.ByUser || got.ReviewStage != store.StageLead {
		t.Fatalf("%+v", got)
	}
	wantEvent(t, f, task.ID, "for_user", "HobStack", codeForUserText)
}

// Without code the root's own task still closes by itself (a question, a check).
func TestOwnRootTaskWithoutCodeStillAutoDone(t *testing.T) {
	f := setup(t)
	task := ownRootTaskOf(t, f, f.lead)
	codeChange(t, f, task.ID, "/p/docs/notes.md") // docs are not code
	mustReconcile(t, f)
	f.fs.finish(f.fs.last(t, f.lead).ID, runner.Outcome{Status: store.RunDone, Result: "answered"})
	f.wantStatus(t, task.Number, store.StatusDone)
}

// A root reports its task with report_done: how_it_works is required for the tree's code, then the task is in Review.
func TestRootReportDoneOnTask(t *testing.T) {
	f := setup(t)
	task := ownRootTaskOf(t, f, f.lead)
	codeChange(t, f, task.ID, "/p/app/Console/CreateOohAdmin.php")
	mustReconcile(t, f)
	c := f.caller(t, f.fs.last(t, f.lead))
	_, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "done", Outcome: "OOH permissions"})
	if err == nil || !strings.Contains(err.Error(), "with its subtasks") {
		t.Fatalf("how_it_works should be required: %v", err)
	}
	how := &store.HowItWorks{Flow: "The command creates the admin.", Parts: []store.HowPart{{Name: "CreateOohAdmin", Role: "creates it"}}}
	out, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "done", Outcome: "OOH permissions", HowItWorks: how})
	if err != nil || out != task.Ref()+" is in Review: the user checks it." {
		t.Fatalf("%q %v", out, err)
	}
	got := f.wantStatus(t, task.Number, store.StatusReview)
	if !got.ByUser || got.HowItWorks == nil || got.Outcome != "OOH permissions" {
		t.Fatalf("%+v", got)
	}
}

// A: take_task brings an existing task (here out of a stage column) to the agent, for the user to review.
func TestTakeTask(t *testing.T) {
	f := setup(t)
	stages, err := f.st.SaveStages(f.p.ID, []store.Stage{{Name: "Jira", Kind: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	jira := store.Task{ProjectID: f.p.ID, Title: "AE-14196 permissions", AssigneeID: f.lead.ID, CreatorID: &f.lead.ID, StageID: &stages[0].ID}
	if err := f.st.CreateTask(&jira); err != nil {
		t.Fatal(err)
	}
	// not from a user message: refused
	if _, err := f.tm.TakeTask(mcp.Caller{ProjectID: f.p.ID, AgentID: f.lead.ID}, jira.Ref()); err == nil || !strings.Contains(err.Error(), "asks you for it in chat") {
		t.Fatalf("%v", err)
	}
	c := f.caller(t, chatRun(t, f, f.lead, "start T-1"))
	out, err := f.tm.TakeTask(c, jira.Ref())
	if err != nil || !strings.HasPrefix(out, "Took T-1.") {
		t.Fatalf("%q %v", out, err)
	}
	got := f.wantStatus(t, jira.Number, store.StatusQueued)
	if got.StageID != nil || !got.ByUser || got.AssigneeID != f.lead.ID {
		t.Fatalf("%+v", got)
	}
	wantEvent(t, f, jira.ID, "taken", "Lead", "Lead took it at your request (out of its column)")
	// someone else's task, or a finished one: refused
	other := f.task(t, "Rook's", f.rook, store.StatusQueued)
	if _, err := f.tm.TakeTask(c, other.Ref()); err == nil || !strings.Contains(err.Error(), "assigned to Rook") {
		t.Fatalf("%v", err)
	}
	done := f.task(t, "Old", f.lead, store.StatusDone)
	if _, err := f.tm.TakeTask(c, done.Ref()); err == nil || !strings.Contains(err.Error(), "already Done") {
		t.Fatalf("%v", err)
	}
}
