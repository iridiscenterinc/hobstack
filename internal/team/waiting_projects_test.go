package team

import (
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// A task that asked a linked project for work waits In progress (not Review, not stuck, not requeued at Stop team)
// and comes back to the queue, with the report on the task, once the project delivers.
func TestTaskWaitsForLinkedProject(t *testing.T) {
	f := setup(t)
	lt := f.task(t, "Export page", f.lead, store.StatusQueued)
	mustReconcile(t, f)
	run := f.fs.last(t, f.lead)
	c := f.caller(t, run)
	if c.TaskID != lt.ID {
		t.Fatalf("the run is not on %s: %+v", lt.Ref(), c)
	}
	bp, broot := linked(t, f)
	text, err := f.tm.RequestProjectWork(c, "Backend", "Add /export", "CSV")
	if err != nil || !strings.Contains(text, "end your run now without report_done") {
		t.Fatalf("%q %v", text, err)
	}
	f.fs.finish(run.ID, runner.Outcome{Status: "done", SessionID: "s-lead", Result: "asked Backend"})

	got, _ := f.st.GetTask(lt.ID)
	if got.Status != store.StatusInProgress {
		t.Fatalf("waiting task: %s", got.Status)
	}
	waiting, err := f.st.WaitingOnByTask(f.p.ID)
	if err != nil || len(waiting[lt.ID]) != 1 || waiting[lt.ID][0].ProjectName != "Backend" || waiting[lt.ID][0].Status != store.ReqPending {
		t.Fatalf("waiting on: %+v %v", waiting, err)
	}
	// not stuck, and Stop team leaves it In progress
	agents, tasks, open, _ := f.tm.stuckInputs(f.p.ID)
	if kind, _, stuck := f.tm.stuckKind(got, agents, tasks, open, false); stuck {
		t.Fatalf("a task waiting on a linked project is %q", kind)
	}
	if ids, _ := f.st.RequeueInProgress(f.p.ID); len(ids) != 0 {
		t.Fatalf("requeued: %v", ids)
	}

	// approved: still waiting, now with the task there
	reqs, _ := f.st.ListPendingWork(bp.ID)
	if err := f.tm.ApproveProjectRequest(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	waiting, _ = f.st.WaitingOnByTask(f.p.ID)
	w := waiting[lt.ID][0]
	if w.Status != store.ReqApproved || w.TaskRef == "" || w.AgentName != broot.Name {
		t.Fatalf("approved: %+v", w)
	}
	if got, _ := f.st.GetTask(lt.ID); got.Status != store.StatusInProgress {
		t.Fatalf("after approve: %s", got.Status)
	}

	// delivered: back in the queue, the report tied to the task
	bt, _ := f.st.GetTask(*w.TaskID)
	bt.Status = store.StatusInProgress
	if err := f.st.SaveTask(&bt); err != nil {
		t.Fatal(err)
	}
	rc := mcp.Caller{ProjectID: bp.ID, AgentID: broot.ID, TaskID: bt.ID, IsRoot: true, FromRequest: true}
	if _, err := f.tm.ReportDone(rc, "", mcp.Report{Summary: "Endpoint /export added"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetTask(lt.ID); got.Status != store.StatusQueued {
		t.Fatalf("after delivery: %s", got.Status)
	}
	msgs, _ := f.st.ListMessages(f.lead.ID)
	found := false
	for _, m := range msgs {
		if m.TaskID != nil && *m.TaskID == lt.ID && strings.Contains(m.Text, "Endpoint /export added") {
			found = true
		}
	}
	if !found {
		t.Fatal("the report is not a note on the waiting task")
	}
	if waiting, _ := f.st.WaitingOnByTask(f.p.ID); len(waiting) != 0 {
		t.Fatalf("still waiting: %+v", waiting)
	}
}

// A dismissed request also releases the task.
func TestDismissReleasesWaitingTask(t *testing.T) {
	f := setup(t)
	lt := f.task(t, "Export page", f.lead, store.StatusInProgress)
	c := f.leadCaller()
	c.TaskID = lt.ID
	bp, _ := linked(t, f)
	if _, err := f.tm.RequestProjectWork(c, "Backend", "Add /export", ""); err != nil {
		t.Fatal(err)
	}
	reqs, _ := f.st.ListPendingWork(bp.ID)
	if err := f.tm.DismissProjectRequest(reqs[0].ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetTask(lt.ID); got.Status != store.StatusQueued {
		t.Fatalf("after dismiss: %s", got.Status)
	}
}
