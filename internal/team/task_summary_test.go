package team

import (
	"reflect"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// create_task keeps the brief on the task (the user's summary)
func TestCreateTaskStoresBrief(t *testing.T) {
	f := setup(t)
	if _, err := f.tm.CreateTask(f.leadCaller(), "Parser", "d", "Rook", "", "", mcp.TaskBrief{Goal: "Parse the spec", DoneWhen: []string{"a", "b"}}); err != nil {
		t.Fatal(err)
	}
	task := f.wantStatus(t, 1, store.StatusQueued)
	if task.Goal != "Parse the spec" || !reflect.DeepEqual(task.DoneWhen, []string{"a", "b"}) {
		t.Fatalf("%+v", task)
	}
}

// a worker's task with done_when, in progress
func (f *fixture) summaryTask(t *testing.T, who store.Agent) store.Task {
	t.Helper()
	task := store.Task{ProjectID: f.p.ID, Title: "Sell form", AssigneeID: who.ID, CreatorID: &f.lead.ID,
		Goal: "Save the lead", DoneWhen: []string{"x", "y"}}
	if err := f.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	task.Status = store.StatusInProgress
	if err := f.st.SaveTask(&task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestReportDoneStoresSummary(t *testing.T) {
	f := setup(t)
	task := f.summaryTask(t, f.rook)
	c := f.workerCaller(f.rook, task.ID)
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "long", Outcome: "o", Met: []int{3}}); err == nil || !strings.Contains(err.Error(), "met") {
		t.Fatalf("met out of range: %v", err)
	}
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "long", Outcome: "Saved", Verified: []string{"tinker"}, NotDone: []string{"HTTP POST"}, Met: []int{2}}); err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetTask(task.ID)
	if got.Outcome != "Saved" || !reflect.DeepEqual(got.DoneMet, []int{2}) || !reflect.DeepEqual(got.Verified, []string{"tinker"}) ||
		!reflect.DeepEqual(got.NotDone, []string{"HTTP POST"}) || got.Result != "long" {
		t.Fatalf("%+v", got)
	}
	// the lead sends it back: the summary stays (the status line says it was sent back)
	if _, err := f.tm.SendBack(f.leadCaller(), task.Ref(), "more"); err != nil {
		t.Fatal(err)
	}
	got, _ = f.st.GetTask(task.ID)
	if got.Outcome != "Saved" || got.SendBacks != 1 {
		t.Fatalf("after send back: %+v", got)
	}
	// the next report overwrites it
	got.Status = store.StatusInProgress
	f.st.SaveTask(&got)
	if _, err := f.tm.ReportDone(c, "", mcp.Report{Summary: "again", Outcome: "All done", Met: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.st.GetTask(task.ID)
	if got.Outcome != "All done" || !reflect.DeepEqual(got.DoneMet, []int{1, 2}) || len(got.Verified) != 0 || len(got.NotDone) != 0 {
		t.Fatalf("second report: %+v", got)
	}
}

// the reviewer / lead reads the Done when list with the marks and the Not done items next to the report
func TestReportedNoteHasDoneWhen(t *testing.T) {
	f := setup(t)
	task := f.summaryTask(t, f.rook)
	if _, err := f.tm.ReportDone(f.workerCaller(f.rook, task.ID), "", mcp.Report{Summary: "long", Outcome: "Saved", NotDone: []string{"HTTP POST"}, Met: []int{2}}); err != nil {
		t.Fatal(err)
	}
	events, _ := f.st.ListTaskEvents(task.ID)
	var body string
	for _, e := range events {
		if e.Kind == "reported" {
			body = e.Body
		}
	}
	for _, want := range []string{"long", "○ 1. x", "✓ 2. y", "Not done:", "- HTTP POST"} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in %q", want, body)
		}
	}
}
