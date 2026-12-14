package team

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// sink records what the Team tells the hooks.
type sink struct {
	moves  []string // "<task id>:<from>><to>"
	events []string // "<task id>:<event>"
}

func (s *sink) Moved(task store.Task, from, to string) {
	s.moves = append(s.moves, itoa(task.ID)+":"+from+">"+to)
}
func (s *sink) Event(task store.Task, event string) {
	s.events = append(s.events, itoa(task.ID)+":"+event)
}
func (s *sink) Held(int64) bool { return false }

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
