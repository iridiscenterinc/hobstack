package team

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// sink records what the Team tells the hooks.
type sink struct {
	moves   []string // "<task id>:<from>><to>"
	events  []string // "<task id>:<event>"
	holdAll bool     // every Moved holds the task until release
	held    map[int64]bool
	stopped []int64 // StopTask calls
}

// release ends the hold of the task.
func (s *sink) release(id int64) { delete(s.held, id) }

func (s *sink) Moved(task store.Task, from, to string) {
	s.moves = append(s.moves, itoa(task.ID)+":"+from+">"+to)
	if s.holdAll {
		if s.held == nil {
			s.held = map[int64]bool{}
		}
		s.held[task.ID] = true
	}
}
func (s *sink) Event(task store.Task, event string) {
	s.events = append(s.events, itoa(task.ID)+":"+event)
}
func (s *sink) Held(id int64) bool { return s.held[id] }
func (s *sink) StopTask(id int64)  { s.stopped = append(s.stopped, id); delete(s.held, id) }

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

// wantEvents checks the recorded events and clears them.
func wantEvents(t *testing.T, s *sink, what string, want ...string) {
	t.Helper()
	got := s.events
	s.events = nil
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%s: events %v, want %v", what, got, want)
	}
}

func hookFixture(t *testing.T) (*fixture, *sink) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	return f, s
}

func TestHookEventTaskCreated(t *testing.T) {
	f, s := hookFixture(t)
	// from the board
	task, err := f.tm.UserCreateTask(f.p.ID, "Board", "", f.rook.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "board", itoa(task.ID)+":task_created")
	// a lead's create_task
	if _, err := f.tm.CreateTask(f.leadCaller(), "Login", "Use JWT", "Rook", "", "", mcp.TaskBrief{}); err != nil {
		t.Fatal(err)
	}
	if len(s.events) != 1 || !strings.HasSuffix(s.events[0], ":task_created") {
		t.Fatalf("create_task: %v", s.events)
	}
	s.events = nil
	// start_task from chat
	run := chatRun(t, f, f.lead, "add the discount id")
	if _, err := f.tm.StartTask(f.caller(t, run), "Save id", "on AWB", "", mcp.TaskBrief{}); err != nil {
		t.Fatal(err)
	}
	if len(s.events) != 1 || !strings.HasSuffix(s.events[0], ":task_created") {
		t.Fatalf("start_task: %v", s.events)
	}
}

func TestHookEventReportAndSentBack(t *testing.T) {
	f, s := hookFixture(t)
	task := f.task(t, "Page", f.rook, store.StatusInProgress)
	id := itoa(task.ID)
	if _, err := f.tm.ReportDone(f.workerCaller(f.rook, task.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "report_done", id+":report_sent")
	// the lead sends it back
	if _, err := f.tm.SendBack(f.leadCaller(), task.Ref(), "redo the header"); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "send_back", id+":sent_back")
	// the user's Send back on a board task
	bt, err := f.tm.UserCreateTask(f.p.ID, "Board", "", f.rook.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.events = nil
	got, _ := f.st.GetTask(bt.ID)
	got.Status, got.ReviewStage = store.StatusReview, store.StageLead
	if err := f.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.UserDecide(bt.ID, false, "again", nil); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "user send back", itoa(bt.ID)+":sent_back")
}

func TestHookEventNeedsYou(t *testing.T) {
	f, s := hookFixture(t)
	// an ask_user question tied to a task
	task := f.task(t, "Page", f.rook, store.StatusInProgress)
	id := itoa(task.ID)
	if _, err := f.tm.AskUser(f.workerCaller(f.rook, task.ID), "Which db?", nil); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "question", id+":needs_you")
	// a question asked in chat (no task) is not a task event
	if _, err := f.tm.AskUser(mcp.Caller{ProjectID: f.p.ID, AgentID: f.lead.ID, RunID: "r"}, "Which color?", nil); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "chat question")

	// an access request on a task: once, a repeated denial merges into the open card
	t2 := f.task(t, "B", f.rook, store.StatusInProgress)
	ar := activeRun{projectID: f.p.ID, taskID: t2.ID}
	den := []runner.Denial{{Tool: "WebFetch", Detail: "https://a.test"}}
	f.tm.recordDenials(ar, f.rook, den)
	wantEvents(t, s, "access", itoa(t2.ID)+":needs_you")
	f.tm.recordDenials(ar, f.rook, den)
	wantEvents(t, s, "access again")

	// blocked: once per opening
	t3 := f.task(t, "C", f.rook, store.StatusInProgress)
	f.tm.work.Lock()
	t3.Status = store.StatusBlocked
	err := f.tm.saveTask(&t3)
	if err == nil {
		err = f.tm.saveTask(&t3) // already blocked
	}
	f.tm.work.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "blocked", itoa(t3.ID)+":needs_you")

	// a report on a board task: the user decides
	bt, err := f.tm.UserCreateTask(f.p.ID, "Board", "", f.rook.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := f.st.GetTask(bt.ID)
	got.Status = store.StatusInProgress
	if err := f.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	s.events = nil
	if _, err := f.tm.ReportDone(f.workerCaller(f.rook, bt.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, s, "user decides", itoa(bt.ID)+":needs_you,"+itoa(bt.ID)+":report_sent")
}

func TestHookEventRunFailed(t *testing.T) {
	f, s := hookFixture(t)
	task := f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	s.events = nil
	f.fs.finish(f.fs.last(t, f.rook).ID, runner.Outcome{Status: store.RunFailed, Error: "boom"})
	if !containsEvent(s.events, itoa(task.ID)+":run_failed") {
		t.Fatalf("failed run: %v", s.events)
	}

	// an account error counts too
	t2 := f.task(t, "B", f.vera, store.StatusQueued)
	mustReconcile(t, f)
	s.events = nil
	f.fs.finish(f.fs.last(t, f.vera).ID, runner.Outcome{Status: store.RunFailed, Error: "Not logged in · Please run /login"})
	if !containsEvent(s.events, itoa(t2.ID)+":run_failed") {
		t.Fatalf("account error: %v", s.events)
	}

	// a user Stop does not
	f2, s2 := hookFixture(t)
	f2.task(t, "S", f2.rook, store.StatusQueued)
	mustReconcile(t, f2)
	run := f2.fs.last(t, f2.rook)
	if err := f2.tm.StopAgent(f2.rook.ID); err != nil {
		t.Fatal(err)
	}
	f2.fs.finish(run.ID, runner.Outcome{Status: store.RunStopped})
	if containsEvent(s2.events, ":run_failed") {
		t.Fatalf("stop: %v", s2.events)
	}
}

func containsEvent(events []string, want string) bool {
	for _, e := range events {
		if strings.Contains(e, want) {
			return true
		}
	}
	return false
}

// Review Focus 1: a task held by a before-move hook starts nothing, and the notes about it wait.
func TestHeldTaskNotStarted(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	rev := f.agent(t, "Rev", &f.lead, nil)
	wes := f.agent(t, "Wes", &f.lead, &rev)
	f.tm.CreateTask(f.leadCaller(), "A", "", "Wes", "", "", mcp.TaskBrief{})
	task := inProgress(t, f, f.wantStatus(t, 1, store.StatusQueued))
	s.holdAll = true
	if _, err := f.tm.ReportDone(f.workerCaller(wes, task.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	s.holdAll = false
	if !s.held[task.ID] {
		t.Fatal("the task should be held")
	}
	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a run started while the task was held")
	}
	if len(undelivered(t, f, rev)) == 0 {
		t.Fatal("the reviewer's note must stay undelivered")
	}
	// the hold ends: the reviewer starts
	s.release(task.ID)
	mustReconcile(t, f)
	if f.fs.count() != n+1 {
		t.Fatalf("the reviewer did not start: %d runs, want %d", f.fs.count(), n+1)
	}

	// a held queued task is not picked, and its notes do not become chat notes
	q := f.task(t, "Queued", f.rook, store.StatusQueued)
	s.held = map[int64]bool{q.ID: true}
	if err := f.tm.noteOnTask(q, f.rook.ID, "answer"); err != nil {
		t.Fatal(err)
	}
	n = f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n {
		t.Fatal("a held queued task (or its note) started a run")
	}
	if len(undelivered(t, f, f.rook)) != 1 {
		t.Fatal("the note on the held task was delivered")
	}
	s.release(q.ID)
	mustReconcile(t, f)
	if got, _ := f.st.GetTask(q.ID); got.Status != store.StatusInProgress {
		t.Fatalf("after the hold: %s", got.Status)
	}
}

func TestHeldTaskRefusesNewMove(t *testing.T) {
	f := setup(t)
	s := &sink{held: map[int64]bool{}}
	f.tm.SetHooks(s)
	want := "a hook is running on "
	check := func(what string, err error) {
		t.Helper()
		var me MoveError
		if !errors.As(err, &me) || !strings.HasPrefix(string(me), want) {
			t.Fatalf("%s: %v", what, err)
		}
	}
	// the user's moves
	q := f.task(t, "Q", f.rook, store.StatusQueued)
	s.held[q.ID] = true
	check("MoveTask", f.tm.MoveTask(q.ID, "done", ""))
	if err := f.tm.MoveTask(q.ID, "done", ""); err.Error() != "a hook is running on "+q.Ref() {
		t.Fatalf("text: %v", err)
	}
	rv := f.task(t, "R", f.rook, store.StatusReview)
	s.held[rv.ID] = true
	check("UserDecide", f.tm.UserDecide(rv.ID, true, "", nil))
	// the agents' tools
	_, err := f.tm.AcceptTask(f.leadCaller(), rv.Ref(), "")
	check("accept_task", err)
	_, err = f.tm.SendBack(f.leadCaller(), rv.Ref(), "redo")
	check("send_back", err)
	ip := f.task(t, "I", f.rook, store.StatusInProgress)
	s.held[ip.ID] = true
	_, err = f.tm.ReportDone(f.workerCaller(f.rook, ip.ID), "", mcp.Report{Summary: "done"})
	check("report_done", err)
	rc := mcp.Caller{ProjectID: f.p.ID, AgentID: f.vera.ID, HasParent: true, IsReviewer: true}
	_, err = f.tm.ReviewApprove(rc, rv.Ref(), "")
	check("review_approve", err)
	_, err = f.tm.ReviewReject(rc, rv.Ref(), "no")
	check("review_reject", err)
	// nothing changed
	if got, _ := f.st.GetTask(rv.ID); got.Status != store.StatusReview {
		t.Fatalf("held task moved: %s", got.Status)
	}
	if got, _ := f.st.GetTask(ip.ID); got.Status != store.StatusInProgress {
		t.Fatalf("held task moved: %s", got.Status)
	}
	// released: the move goes through
	s.release(q.ID)
	if err := f.tm.MoveTask(q.ID, "done", ""); err != nil {
		t.Fatal(err)
	}
}

func TestStopTaskStopsHooks(t *testing.T) {
	f, s := hookFixture(t)
	q := f.task(t, "Q", f.rook, store.StatusQueued)
	if err := f.tm.StopTask(q.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.stopped) != 1 || s.stopped[0] != q.ID {
		t.Fatalf("StopTask: %v", s.stopped)
	}
	s.stopped = nil
	d := f.task(t, "D", f.rook, store.StatusQueued)
	if _, err := f.tm.ArchiveTask(d.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.stopped) != 1 || s.stopped[0] != d.ID {
		t.Fatalf("Delete: %v", s.stopped)
	}
}

func TestStuckSkipsHeld(t *testing.T) {
	f := setup(t)
	s := &sink{held: map[int64]bool{}}
	f.tm.SetHooks(s)
	f.st.SetPaused(f.p.ID, false)
	task := f.task(t, "A", f.rook, store.StatusReview)
	s.held[task.ID] = true
	markDelivered(t, f, f.lead)
	t0 := task.UpdatedAt.Add(6 * time.Minute)
	if err := f.tm.CheckStuck(t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetTask(task.ID); got.NudgedAt != nil {
		t.Fatal("a held task was nudged")
	}
	if len(undelivered(t, f, f.lead)) != 0 {
		t.Fatal("the lead was woken for a held task")
	}
	if err := f.tm.Nudge(task.ID, t0); !errors.Is(err, ErrNotStuck) {
		t.Fatalf("Nudge: %v", err)
	}
	s.release(task.ID)
	if err := f.tm.CheckStuck(t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.st.GetTask(task.ID); got.NudgedAt == nil {
		t.Fatal("not nudged after the hold")
	}
}

// A before-move hook on queued -> in progress holds the task as Reconcile sets it In progress: the
// run does not start; it starts after the hold ends.
func TestHeldAtStartRunStartsAfterRelease(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	task := f.task(t, "A", f.rook, store.StatusQueued)
	s.holdAll = true
	n := f.fs.count()
	mustReconcile(t, f)
	s.holdAll = false
	if f.fs.count() != n {
		t.Fatalf("the run started while the task was held: %v %v", f.fs.specs[n].Key, s.moves)
	}
	got, _ := f.st.GetTask(task.ID)
	if got.Status != store.StatusInProgress || !s.held[task.ID] {
		t.Fatalf("task %s held=%v", got.Status, s.held[task.ID])
	}
	mustReconcile(t, f) // still held
	if f.fs.count() != n {
		t.Fatal("the run started while the task was still held")
	}
	s.release(task.ID)
	mustReconcile(t, f)
	if f.fs.count() != n+1 {
		t.Fatalf("the run did not start after the hold: %d, want %d", f.fs.count(), n+1)
	}
	mustReconcile(t, f)
	if f.fs.count() != n+1 {
		t.Fatal("started twice")
	}

	// a task that left In progress while held is forgotten: no run
	q := f.task(t, "B", f.vera, store.StatusQueued)
	s.holdAll = true
	mustReconcile(t, f)
	s.holdAll = false
	got, _ = f.st.GetTask(q.ID)
	got.Status = store.StatusQueued
	got.Stopped = true
	if err := f.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	s.release(q.ID)
	n = f.fs.count()
	mustReconcile(t, f)
	f.tm.mu.Lock()
	_, kept := f.tm.lateStart[q.ID]
	f.tm.mu.Unlock()
	if kept || f.fs.count() != n {
		t.Fatalf("kept=%v runs %d, want %d", kept, f.fs.count(), n)
	}
}

// The decision note of a held report waits for the release even if the decider has other work.
func TestHeldReportNoteWaitsForRelease(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	f.task(t, "Other", f.vera, store.StatusReview) // the lead decides this one now
	f.tm.note(f.p.ID, f.lead.ID, "Other is waiting", false)
	held := f.task(t, "Held", f.rook, store.StatusInProgress)
	s.holdAll = true
	if _, err := f.tm.ReportDone(f.workerCaller(f.rook, held.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	s.holdAll = false
	mustReconcile(t, f) // the lead starts for "Other", not for the held report
	run := f.fs.last(t, f.lead)
	if strings.Contains(turn(run), "Held") {
		t.Fatalf("the lead got the held task's note early: %s", turn(run))
	}
	if len(undelivered(t, f, f.lead)) != 1 {
		t.Fatalf("the held note should wait: %+v", undelivered(t, f, f.lead))
	}
	f.fs.finish(run.ID, runner.Outcome{Status: store.RunDone})
	s.release(held.ID)
	n := f.fs.count()
	mustReconcile(t, f)
	if f.fs.count() != n+1 || len(undelivered(t, f, f.lead)) != 0 {
		t.Fatalf("the lead was not woken after the hold: runs %d, want %d", f.fs.count(), n+1)
	}
}

// A user message to a reviewer whose only decision is held is answered at once.
func TestHeldDecisionDoesNotBlockChat(t *testing.T) {
	f := setup(t)
	s := &sink{}
	f.tm.SetHooks(s)
	rev := f.agent(t, "Rev", &f.lead, nil)
	wes := f.agent(t, "Wes", &f.lead, &rev)
	f.tm.CreateTask(f.leadCaller(), "A", "", "Wes", "", "", mcp.TaskBrief{})
	task := inProgress(t, f, f.wantStatus(t, 1, store.StatusQueued))
	s.holdAll = true
	if _, err := f.tm.ReportDone(f.workerCaller(wes, task.ID), "", mcp.Report{Summary: "done"}); err != nil {
		t.Fatal(err)
	}
	s.holdAll = false
	if _, err := f.tm.UserMessage(rev.ID, "how is it going?", nil); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if _, ok := f.fs.lastOK(rev); !ok {
		t.Fatal("the reviewer did not answer the chat message")
	}
	if strings.Contains(turn(f.fs.last(t, rev)), "Check it with review_approve") {
		t.Fatal("the held review note was delivered early")
	}
	if len(undelivered(t, f, rev)) != 1 {
		t.Fatal("the held review note should wait")
	}
}

func TestHeldTaskRefusesBlockedMoves(t *testing.T) {
	f := setup(t)
	s := &sink{held: map[int64]bool{}}
	f.tm.SetHooks(s)
	b := f.task(t, "B", f.rook, store.StatusBlocked)
	s.held[b.ID] = true
	for _, err := range []error{f.tm.AcceptBlocked(b.ID), f.tm.Unblock(b.ID)} {
		var me MoveError
		if !errors.As(err, &me) || string(me) != "a hook is running on "+b.Ref() {
			t.Fatalf("got %v", err)
		}
	}
}
