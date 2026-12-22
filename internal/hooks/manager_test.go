package hooks

import (
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/store"
)

// A fake process: it ends when the test sends an exit code on done, or when it is killed.
type fakeProc struct {
	command string
	dir     string
	env     []string
	out     io.Writer
	done    chan int
	killed  chan struct{}
	once    sync.Once
}

func (p *fakeProc) Wait() (int, error) {
	select {
	case c := <-p.done:
		return c, nil
	case <-p.killed:
		return -1, nil
	}
}

func (p *fakeProc) Kill() error {
	p.once.Do(func() { close(p.killed) })
	return nil
}

// fakeExec hands every started process to the test through started.
type fakeExec struct{ started chan *fakeProc }

func (f *fakeExec) Start(dir string, env []string, command string, out io.Writer) (Proc, error) {
	p := &fakeProc{command: command, dir: dir, env: env, out: out, done: make(chan int, 1), killed: make(chan struct{})}
	f.started <- p
	return p, nil
}

type note struct {
	taskID int64
	text   string
}

type fakeNotifier struct {
	notes chan note
	kicks chan int64
}

func (n *fakeNotifier) NoteOnTask(task store.Task, text string) error {
	n.notes <- note{task.ID, text}
	return nil
}

func (n *fakeNotifier) Kick(projectID int64) { n.kicks <- projectID }

type env struct {
	st      *store.Store
	m       *Manager
	ex      *fakeExec
	n       *fakeNotifier
	project store.Project
	lead    store.Agent
	dbPath  string
}

func setup(t *testing.T) *env {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "t.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	web, api := t.TempDir(), t.TempDir()
	p := store.Project{Name: "Shop", Folders: []store.Folder{{Name: "web", Path: web}, {Name: "api", Path: api}}}
	lead, err := st.CreateProject(&p)
	if err != nil {
		t.Fatal(err)
	}
	p, _ = st.GetProject(p.ID)
	e := &env{st: st, ex: &fakeExec{started: make(chan *fakeProc, 100)},
		n: &fakeNotifier{notes: make(chan note, 100), kicks: make(chan int64, 100)}, project: p, lead: lead, dbPath: dbPath}
	e.m = New(st, e.n, func(int64, string, any) {}, e.ex)
	e.m.finished = make(chan int64, 100)
	t.Cleanup(e.m.KillAll)
	return e
}

func (e *env) task(t *testing.T, assignee int64) store.Task {
	t.Helper()
	tk := store.Task{ProjectID: e.project.ID, Title: "Checkout page", AssigneeID: assignee}
	if err := e.st.CreateTask(&tk); err != nil {
		t.Fatal(err)
	}
	return tk
}

func (e *env) rule(t *testing.T, h store.Hook) store.Hook {
	t.Helper()
	h.ProjectID, h.Enabled = e.project.ID, true
	if h.Action == "" {
		h.Action = store.HookActionCommand
	}
	if err := e.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	return h
}

// moved saves the task in column to (as the team does before telling the hooks), then calls Moved.
func (e *env) moved(t *testing.T, tk store.Task, from, to string) {
	t.Helper()
	status := map[string]string{"queued": store.StatusQueued, "in_progress": store.StatusInProgress,
		"review": store.StatusReview, "done": store.StatusDone}[to]
	if status == "" {
		t.Fatalf("moved: column %q", to)
	}
	got, err := e.st.GetTask(tk.ID)
	if err != nil {
		t.Fatal(err)
	}
	got.Status = status
	if err := e.st.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	e.m.Moved(got, from, to)
}

const wait = 5 * time.Second

func (e *env) next(t *testing.T) *fakeProc {
	t.Helper()
	select {
	case p := <-e.ex.started:
		return p
	case <-time.After(wait):
		t.Fatal("no command started")
	}
	return nil
}

// noStart: nothing starts within a short while (a negative check; it can only pass wrongly, never flake).
func (e *env) noStart(t *testing.T) {
	t.Helper()
	select {
	case p := <-e.ex.started:
		t.Fatalf("unexpected start: %q", p.command)
	case <-time.After(50 * time.Millisecond):
	}
}

func (e *env) kick(t *testing.T) {
	t.Helper()
	select {
	case <-e.n.kicks:
	case <-time.After(wait):
		t.Fatal("no kick")
	}
}

func (e *env) finished(t *testing.T) int64 {
	t.Helper()
	select {
	case id := <-e.m.finished:
		return id
	case <-time.After(wait):
		t.Fatal("no run finished")
	}
	return 0
}

func (e *env) drainNotes() []note {
	var out []note
	for {
		select {
		case n := <-e.n.notes:
			out = append(out, n)
		default:
			return out
		}
	}
}

func (e *env) runs(t *testing.T, taskID int64) []store.HookRun {
	t.Helper()
	list, err := e.st.ListHookRuns(taskID)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestBeforeMoveHoldsUntilCommandsEnd(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "check", Event: store.HookBeforeMove, FromCol: "in_progress", ToCol: "review", Text: "make check"})
	e.rule(t, store.Hook{Name: "remind", Event: store.HookBeforeMove, Action: store.HookActionInstruction, Text: "update the changelog"})
	e.rule(t, store.Hook{Name: "notify", Event: store.HookEnteredColumn, Column: "review", Text: "notify.sh"})
	e.rule(t, store.Hook{Name: "review-tip", Event: store.HookEnteredColumn, Column: "review", Action: store.HookActionInstruction, Text: "list the risks"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "in_progress", "review")
	p := e.next(t)
	if p.command != "make check" {
		t.Fatalf("first command: %q", p.command)
	}
	if !e.m.Held(tk.ID) {
		t.Fatal("not held while the before-move command runs")
	}
	v := e.m.View(tk.ID)
	if v.HeldColumn != "in_progress" || v.Running == nil || v.Running.HookName != "check" {
		t.Fatalf("view: %+v", v)
	}
	if notes := e.drainNotes(); len(notes) != 0 {
		t.Fatalf("notes before the move ended: %+v", notes)
	}

	p.done <- 0
	e.kick(t)
	if e.m.Held(tk.ID) {
		t.Fatal("still held after the command ended")
	}
	notes := e.drainNotes()
	if len(notes) != 2 || !strings.Contains(notes[0].text, "update the changelog") || !strings.Contains(notes[1].text, "list the risks") {
		t.Fatalf("notes: %+v", notes)
	}
	enter := e.next(t)
	if enter.command != "notify.sh" {
		t.Fatalf("entered-column command: %q", enter.command)
	}
	if e.m.Held(tk.ID) {
		t.Fatal("an entered-column command must not hold")
	}
	enter.done <- 0
	e.finished(t)
	e.finished(t)

	runs := e.runs(t, tk.ID)
	if len(runs) != 2 || runs[1].Status != store.HookStatusDone || runs[1].ExitCode == nil || *runs[1].ExitCode != 0 {
		t.Fatalf("runs: %+v", runs)
	}
	if runs[1].FromCol != "in_progress" || runs[1].ToCol != "review" || runs[1].Event != store.HookBeforeMove {
		t.Fatalf("run columns: %+v", runs[1])
	}
	events, _ := e.st.ListTaskEvents(tk.ID)
	found := false
	for _, ev := range events {
		if ev.Kind == "hook" && strings.HasPrefix(ev.Text, "Hook check · exit 0 · ") && ev.Actor == "HobStack" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no hook event: %+v", events)
	}
}

func TestStopHookKillsAndReleases(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "slow", Event: store.HookBeforeMove, Text: "sleep 1000"})
	e.rule(t, store.Hook{Name: "after", Event: store.HookEnteredColumn, Column: "done", Text: "after.sh"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "review", "done")
	p := e.next(t)
	v := e.m.View(tk.ID)
	if v.Running == nil {
		t.Fatal("no running run in view")
	}
	if err := e.m.Stop(v.Running.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.killed:
	case <-time.After(wait):
		t.Fatal("not killed")
	}
	e.kick(t)
	if e.m.Held(tk.ID) {
		t.Fatal("still held after Stop")
	}
	if after := e.next(t); after.command != "after.sh" {
		t.Fatalf("entered-column command: %q", after.command)
	}
	runs := e.runs(t, tk.ID)
	if runs[len(runs)-1].Status != store.HookStatusStopped {
		t.Fatalf("status: %+v", runs[len(runs)-1])
	}
	got, _ := e.st.GetTask(tk.ID)
	if got.HookFailed != "slow" {
		t.Fatalf("hook failed label: %q", got.HookFailed)
	}
}

func TestHookFailedLabelSetAndCleared(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "lint", Event: store.HookBeforeMove, FromCol: "in_progress", Text: "lint"})
	e.rule(t, store.Hook{Name: "announce", Event: store.HookTaskCreated, Text: "announce"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "in_progress", "review")
	p := e.next(t)
	p.done <- 2
	e.kick(t)
	got, _ := e.st.GetTask(tk.ID)
	if got.HookFailed != "lint" {
		t.Fatalf("label after failure: %q", got.HookFailed)
	}
	runs := e.runs(t, tk.ID)
	if runs[0].Status != store.HookStatusFailed || runs[0].ExitCode == nil || *runs[0].ExitCode != 2 {
		t.Fatalf("run: %+v", runs[0])
	}

	// A new move (no hook matches review -> done) clears it at once.
	e.moved(t, got, "review", "done")
	got, _ = e.st.GetTask(tk.ID)
	if got.HookFailed != "" {
		t.Fatalf("label after a new move: %q", got.HookFailed)
	}

	// Another event's failure sets it too.
	e.m.Event(got, store.HookTaskCreated)
	p = e.next(t)
	p.done <- 1
	e.finished(t)
	e.finished(t) // drain: the lint run finished earlier
	got, _ = e.st.GetTask(tk.ID)
	if got.HookFailed != "announce" {
		t.Fatalf("label after an event failure: %q", got.HookFailed)
	}
}

func TestTwoTransitionsQueue(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "gate", Event: store.HookBeforeMove, Text: "gate"})
	e.rule(t, store.Hook{Name: "in-review", Event: store.HookEnteredColumn, Column: "review", Text: "enter-review"})
	e.rule(t, store.Hook{Name: "in-done", Event: store.HookEnteredColumn, Column: "done", Text: "enter-done"})
	tk := e.task(t, e.lead.ID)

	// One operation: the report is accepted at once (In progress -> Review -> Done).
	e.moved(t, tk, "in_progress", "review")
	e.moved(t, tk, "review", "done")
	first := e.next(t)
	if first.command != "gate" || !hasEnv(first.env, "HOBSTACK_TO=Review") {
		t.Fatalf("first: %q %v", first.command, first.env)
	}
	e.noStart(t) // the second transition waits for the first
	if v := e.m.View(tk.ID); v.HeldColumn != "in_progress" {
		t.Fatalf("held column during the first: %q", v.HeldColumn)
	}

	first.done <- 0
	// The entered-column hook of Review and the second transition's gate start (in any order).
	a, b := e.next(t), e.next(t)
	var gate2, enterReview *fakeProc
	for _, p := range []*fakeProc{a, b} {
		switch p.command {
		case "gate":
			gate2 = p
		case "enter-review":
			enterReview = p
		}
	}
	if gate2 == nil || enterReview == nil {
		t.Fatalf("after the first: %q, %q", a.command, b.command)
	}
	if !hasEnv(gate2.env, "HOBSTACK_FROM=Review") || !hasEnv(gate2.env, "HOBSTACK_TO=Done") {
		t.Fatalf("second gate env: %v", gate2.env)
	}
	if v := e.m.View(tk.ID); v.HeldColumn != "review" || !e.m.Held(tk.ID) {
		t.Fatalf("held column during the second: %+v", v)
	}
	enterReview.done <- 0
	gate2.done <- 0
	e.kick(t)
	if e.m.Held(tk.ID) {
		t.Fatal("still held after both transitions")
	}
	if done := e.next(t); done.command != "enter-done" {
		t.Fatalf("entered Done: %q", done.command)
	}
}

func TestConcurrencyCapFour(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "build", Event: store.HookTaskCreated, Text: "build"})
	var tasks []store.Task
	for i := 0; i < 5; i++ {
		tk := e.task(t, e.lead.ID)
		tasks = append(tasks, tk)
		e.m.Event(tk, store.HookTaskCreated)
	}
	var procs []*fakeProc
	for i := 0; i < 4; i++ {
		procs = append(procs, e.next(t))
	}
	e.noStart(t)
	if got := e.m.Busy(); got != 4 {
		t.Fatalf("busy: %d", got)
	}
	if runs := e.runs(t, tasks[4].ID); len(runs) != 1 || runs[0].Status != store.HookStatusWaiting {
		t.Fatalf("fifth: %+v", runs)
	}
	if v := e.m.View(tasks[4].ID); len(v.Waiting) != 1 || v.Waiting[0] != "build" || v.Running != nil {
		t.Fatalf("fifth view: %+v", v)
	}
	procs[0].done <- 0
	fifth := e.next(t)
	if runs := e.runs(t, tasks[4].ID); runs[0].Status != store.HookStatusRunning {
		t.Fatalf("fifth after a slot freed: %+v", runs)
	}
	for _, p := range append(procs[1:], fifth) {
		p.done <- 0
	}
	for i := 0; i < 5; i++ {
		e.finished(t)
	}
	if got := e.m.Busy(); got != 0 {
		t.Fatalf("busy at the end: %d", got)
	}
}

func TestInstructionOnlyDoesNotHold(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "remind", Event: store.HookBeforeMove, Action: store.HookActionInstruction, Text: "write the summary"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "in_progress", "review")
	if e.m.Held(tk.ID) {
		t.Fatal("an instruction-only before-move must not hold")
	}
	notes := e.drainNotes()
	if len(notes) != 1 || notes[0].taskID != tk.ID || !strings.Contains(notes[0].text, "write the summary") {
		t.Fatalf("notes: %+v", notes)
	}
	select {
	case <-e.n.kicks:
		t.Fatal("kick without a hold")
	default:
	}
}

func TestNoAssigneeInstructionSkipped(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "triage", Event: store.HookTaskCreated, Action: store.HookActionInstruction, Text: "triage it"})
	tk := e.task(t, e.lead.ID)
	tk.AssigneeID = 0 // the saved row needs an agent; the value the team passes has none

	e.m.Event(tk, store.HookTaskCreated)
	if notes := e.drainNotes(); len(notes) != 0 {
		t.Fatalf("note without an assignee: %+v", notes)
	}
	events, _ := e.st.ListTaskEvents(tk.ID)
	if len(events) != 1 || events[0].Kind != "hook" || !strings.Contains(events[0].Text, "triage") || !strings.Contains(events[0].Text, "skipped") {
		t.Fatalf("events: %+v", events)
	}
}

func TestRecoverInterrupts(t *testing.T) {
	e := setup(t)
	tk := e.task(t, e.lead.ID)
	r := store.HookRun{ProjectID: e.project.ID, TaskID: tk.ID, HookName: "deploy", Event: store.HookBeforeMove, Status: store.HookStatusWaiting}
	if err := e.st.CreateHookRun(&r); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetHookRunRunning(r.ID); err != nil {
		t.Fatal(err)
	}

	if err := e.m.Recover(); err != nil {
		t.Fatal(err)
	}
	runs := e.runs(t, tk.ID)
	if runs[0].Status != store.HookStatusInterrupted {
		t.Fatalf("status: %+v", runs[0])
	}
	got, _ := e.st.GetTask(tk.ID)
	if got.HookFailed != "deploy" {
		t.Fatalf("label: %q", got.HookFailed)
	}
	if e.m.Held(tk.ID) {
		t.Fatal("held after Recover")
	}
	e.noStart(t)
}

func TestEnvVariables(t *testing.T) {
	e := setup(t)
	second := e.project.Folders[1].Path
	fid := e.project.Folders[1].ID
	dev := store.Agent{ProjectID: e.project.ID, Name: "Dev", Role: "Dev", Model: "sonnet", FolderID: &fid}
	if err := e.st.CreateAgent(&dev); err != nil {
		t.Fatal(err)
	}
	e.rule(t, store.Hook{Name: "gate", Event: store.HookBeforeMove, Text: "gate"})
	e.rule(t, store.Hook{Name: "made", Event: store.HookTaskCreated, Text: "made"})
	tk := e.task(t, dev.ID)

	e.moved(t, tk, "in_progress", "review")
	p := e.next(t)
	if p.dir != second {
		t.Fatalf("dir: %q, want %q", p.dir, second)
	}
	want := []string{
		"HOBSTACK_PROJECT=" + itoa(e.project.ID),
		"HOBSTACK_PROJECT_NAME=Shop",
		"HOBSTACK_TASK=" + tk.Ref(),
		"HOBSTACK_TASK_ID=" + itoa(tk.ID),
		"HOBSTACK_TASK_TITLE=Checkout page",
		"HOBSTACK_AGENT=Dev",
		"HOBSTACK_EVENT=before_move",
		"HOBSTACK_FROM=In progress",
		"HOBSTACK_TO=Review",
	}
	for _, w := range want {
		if !hasEnv(p.env, w) {
			t.Fatalf("missing %q in %v", w, p.env)
		}
	}
	if !hasEnvKey(p.env, "PATH") {
		t.Fatal("the process environment is not inherited")
	}
	p.done <- 0
	e.kick(t)

	// Not a move: no FROM / TO; unassigned: the project's first folder and an empty agent.
	other := e.task(t, e.lead.ID)
	other.AssigneeID = 0
	e.m.Event(other, store.HookTaskCreated)
	p = e.next(t)
	if p.dir != e.project.Folders[0].Path {
		t.Fatalf("unassigned dir: %q", p.dir)
	}
	if !hasEnv(p.env, "HOBSTACK_AGENT=") || !hasEnv(p.env, "HOBSTACK_EVENT=task_created") ||
		hasEnvKey(p.env, "HOBSTACK_FROM") || hasEnvKey(p.env, "HOBSTACK_TO") {
		t.Fatalf("event env: %v", p.env)
	}
	p.done <- 0
}

func TestStopTaskEndsHold(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "gate", Event: store.HookBeforeMove, Text: "gate"})
	e.rule(t, store.Hook{Name: "after", Event: store.HookEnteredColumn, Column: "done", Text: "after"})
	tk := e.task(t, e.lead.ID)

	e.moved(t, tk, "in_progress", "review")
	e.moved(t, tk, "review", "done")
	p := e.next(t)
	e.m.StopTask(tk.ID)
	select {
	case <-p.killed:
	case <-time.After(wait):
		t.Fatal("not killed")
	}
	if e.m.Held(tk.ID) {
		t.Fatal("held after StopTask")
	}
	e.kick(t)
	e.finished(t)
	e.noStart(t) // the queued transition and the entered-column hooks are dropped
	got, _ := e.st.GetTask(tk.ID)
	if got.HookFailed != "gate" {
		t.Fatalf("label: %q", got.HookFailed)
	}
}

func TestKillAllInterrupts(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "gate", Event: store.HookBeforeMove, Text: "gate"})
	tk := e.task(t, e.lead.ID)
	e.moved(t, tk, "in_progress", "review")
	e.moved(t, tk, "review", "done") // queued behind the first
	e.next(t)
	e.m.KillAll()
	if e.m.Held(tk.ID) || e.m.Busy() != 0 {
		t.Fatal("still held / busy after KillAll")
	}
	runs := e.runs(t, tk.ID)
	if len(runs) != 1 || runs[0].Status != store.HookStatusInterrupted {
		t.Fatalf("runs: %+v", runs)
	}
	if got, _ := e.st.GetTask(tk.ID); got.HookFailed != "gate" {
		t.Fatalf("label after KillAll: %q", got.HookFailed)
	}
	// After KillAll nothing new starts.
	e.moved(t, tk, "review", "done")
	e.noStart(t)
}

func TestOutputStreamedAndSaved(t *testing.T) {
	e := setup(t)
	chunks := make(chan string, 100)
	e.m.emit = func(_ int64, typ string, data any) {
		if d, ok := data.(map[string]any); ok && typ == "hook" {
			if c, ok := d["chunk"].(string); ok {
				chunks <- c
			}
		}
	}
	e.rule(t, store.Hook{Name: "say", Event: store.HookTaskCreated, Text: "say"})
	tk := e.task(t, e.lead.ID)
	e.m.Event(tk, store.HookTaskCreated)
	p := e.next(t)
	io.WriteString(p.out, "hello ")
	io.WriteString(p.out, "world\n")
	p.done <- 0
	e.finished(t)
	var got string
	for got != "hello world\n" {
		select {
		case c := <-chunks:
			got += c
		case <-time.After(wait):
			t.Fatalf("streamed: %q", got)
		}
	}
	if runs := e.runs(t, tk.ID); runs[0].Output != "hello world\n" {
		t.Fatalf("saved output: %q", runs[0].Output)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func hasEnv(env []string, kv string) bool {
	for _, x := range env {
		if x == kv {
			return true
		}
	}
	return false
}

func hasEnvKey(env []string, key string) bool {
	for _, x := range env {
		if strings.HasPrefix(x, key+"=") {
			return true
		}
	}
	return false
}

func TestRunningDirs(t *testing.T) {
	e := setup(t)
	e.rule(t, store.Hook{Name: "build", Event: store.HookTaskCreated, Text: "build"})
	if d := e.m.RunningDirs(); len(d) != 0 {
		t.Fatalf("idle: %v", d)
	}
	tk := e.task(t, e.lead.ID)
	e.m.Event(tk, store.HookTaskCreated)
	p := e.next(t)
	d := e.m.RunningDirs()
	if len(d) != 1 || d[0] == "" {
		t.Fatalf("running: %v", d)
	}
	p.done <- 0
	e.finished(t)
	if d := e.m.RunningDirs(); len(d) != 0 {
		t.Fatalf("after end: %v", d)
	}
}
