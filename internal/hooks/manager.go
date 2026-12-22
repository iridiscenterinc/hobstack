// Package hooks runs the project hooks of HobStack's own task events (group B): the commands in
// the background (at most 4 at once per project), recorded in hook_runs with their output streamed
// over SSE, and the instructions as notes to the task's assignee. During its before-move commands a
// task is "held": its state is already saved, but the board draws it in the column it came from and
// the team does nothing on it until the commands end (transition.go).
//
// Concurrency: one mutex (Manager.mu) guards the in-memory state (live runs, per-task transition
// queues, per-project slots). It is never held while calling the store, the Notifier, emit or a
// process. Every command runs in a goroutine; Moved / Event only record and start goroutines.
package hooks

import (
	"fmt"
	"log"
	"sort"
	"sync"
	"time"

	"hobstack/internal/store"
)

// Notifier is the part of the team the hooks talk to. Its methods never take the team's lock,
// so they may be called from Moved / Event and from any goroutine.
type Notifier interface {
	NoteOnTask(task store.Task, text string) error // a note to the task's assignee on the task; wakes it
	Kick(projectID int64)                          // the team looks again at the project's tasks
}

// MaxRunning: at most this many hook commands run at once per project; the rest wait in order.
const MaxRunning = 4

// actor of the task events written here.
const actor = "HobStack"

// TaskHooks is what the task's card and modal show about its hooks right now.
type TaskHooks struct {
	HeldColumn string         `json:"heldColumn"` // the column the task is drawn in while held; "" = not held
	Running    *store.HookRun `json:"running"`    // the task's running command (with its output so far); nil = none
	Waiting    []string       `json:"waiting"`    // names of the task's commands that wait to run
}

// The life of a live run.
const (
	statePending  = iota // created, its chain has not reached it yet
	stateQueued          // waiting for a free slot of the project
	stateStarting        // has a slot, the process is being started
	stateRunning         // the process runs
	stateEnded           // stopped before it started (the chain will record it)
)

// liveRun is a command run that has not finished yet.
type liveRun struct {
	run     store.HookRun // the row (ID, names, columns); Status / StartedAt kept current
	command string
	dir     string
	env     []string
	trans   *transition // the before-move transition it belongs to; nil = other events

	state     int
	stopReq   bool          // Stop hook / StopTask / KillAll asked it to end
	interrupt bool          // KillAll: ends as interrupted, not stopped
	wake      chan struct{} // closed when a queued run gets a slot or is stopped
	proc      Proc
	out       *output
}

// Manager runs the hooks of every project. It implements team.HookSink.
type Manager struct {
	st   *store.Store
	n    Notifier
	emit func(projectID int64, typ string, data any)
	ex   Execer

	mu     sync.Mutex
	runs   map[int64]*liveRun   // by run id
	tasks  map[int64]*taskState // by task id (transition.go)
	busy   map[int64]int        // running commands per project
	queue  map[int64][]*liveRun // runs waiting for a slot, per project, in order
	closed bool                 // KillAll: nothing new starts
	wg     sync.WaitGroup       // the chain goroutines

	finished chan int64 // tests: gets the run id after a run's end was fully recorded; nil = off
}

// New makes the manager. emit sends an SSE event to a project's pages (nil = none).
func New(st *store.Store, n Notifier, emit func(projectID int64, typ string, data any), ex Execer) *Manager {
	if emit == nil {
		emit = func(int64, string, any) {}
	}
	return &Manager{st: st, n: n, emit: emit, ex: ex,
		runs: map[int64]*liveRun{}, tasks: map[int64]*taskState{}, busy: map[int64]int{}, queue: map[int64][]*liveRun{}}
}

// statusChanged tells the task's pages to reload its hooks state.
func (m *Manager) statusChanged(projectID, taskID int64) {
	m.emit(projectID, "hook", map[string]any{"taskId": taskID})
}

// rulesFor returns the project's enabled rules of event that pass keep (nil = all), in list order.
// The rules are copied now: editing a rule later does not change what already fired.
func (m *Manager) rulesFor(projectID int64, event string, keep func(store.Hook) bool) []store.Hook {
	all, err := m.st.ListHooks(projectID)
	if err != nil {
		log.Printf("hooks: project %d: %v", projectID, err)
		return nil
	}
	var out []store.Hook
	for _, h := range all {
		if h.Enabled && h.Event == event && (keep == nil || keep(h)) {
			out = append(out, h)
		}
	}
	return out
}

// split separates command rules from instruction rules, keeping the order of each.
func split(rules []store.Hook) (commands, instructions []store.Hook) {
	for _, h := range rules {
		if h.Action == store.HookActionCommand {
			commands = append(commands, h)
		} else {
			instructions = append(instructions, h)
		}
	}
	return commands, instructions
}

// Event runs the rules of a task event that is not a move (task_created, report_sent, sent_back,
// needs_you, run_failed): instructions go as notes at once, commands start in the background.
func (m *Manager) Event(task store.Task, event string) {
	if m.isClosed() {
		return
	}
	commands, instructions := split(m.rulesFor(task.ProjectID, event, nil))
	m.instruct(task, instructions)
	m.startChain(task, event, "", "", commands, nil, nil)
}

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// instruct sends each instruction rule as one note to the task's assignee; without an assignee
// the instruction is recorded on the task as skipped.
func (m *Manager) instruct(task store.Task, rules []store.Hook) {
	if len(rules) == 0 {
		return
	}
	_, assigned := m.assignee(task)
	for _, h := range rules {
		if !assigned {
			m.taskEvent(task.ID, fmt.Sprintf("Hook %s · instruction skipped (no assignee)", h.Name))
			continue
		}
		if err := m.n.NoteOnTask(task, fmt.Sprintf("Project hook %q: %s", h.Name, h.Text)); err != nil {
			log.Printf("hooks: task %d: note: %v", task.ID, err)
		}
	}
}

// assignee returns the agent the task is assigned to; false when there is none (no id, a missing
// row, or an agent that was deleted).
func (m *Manager) assignee(task store.Task) (store.Agent, bool) {
	if task.AssigneeID == 0 {
		return store.Agent{}, false
	}
	a, err := m.st.GetAgent(task.AssigneeID)
	if err != nil || a.Deleted {
		return store.Agent{}, false
	}
	return a, true
}

// taskEvent adds a "hook" step to the task's history.
func (m *Manager) taskEvent(taskID int64, text string) {
	e := store.TaskEvent{TaskID: taskID, Kind: "hook", Actor: actor, Text: text}
	if err := m.st.AddTaskEvent(&e); err != nil {
		log.Printf("hooks: task %d: event: %v", taskID, err)
	}
}

// Stop ends one run (Stop hook): a running command is killed with its children, a waiting one
// never starts. It counts as finished for the move that waits on it.
func (m *Manager) Stop(runID int64) error {
	m.mu.Lock()
	r := m.runs[runID]
	if r == nil {
		m.mu.Unlock()
		return store.ErrNotFound
	}
	p := m.stopLocked(r, false)
	m.mu.Unlock()
	if p != nil {
		return p.Kill()
	}
	return nil
}

// Busy is the number of hook commands running now, in every project (the automatic update
// waits for 0, like for agents).
func (m *Manager) Busy() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, r := range m.runs {
		if r.state == stateStarting || r.state == stateRunning {
			n++
		}
	}
	return n
}

// RunningDirs are the folders of the hook commands running now, in every project (the git / Docker actions'
// guard refuses to act in them).
func (m *Manager) RunningDirs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var dirs []string
	for _, r := range m.runs {
		if (r.state == stateStarting || r.state == stateRunning) && r.dir != "" {
			dirs = append(dirs, r.dir)
		}
	}
	return dirs
}

// KillAll is for quit and a manual update: every run ends as interrupted, nothing new starts and
// nothing stays held. It waits (a few seconds at most) for the runs to be recorded.
func (m *Manager) KillAll() {
	m.mu.Lock()
	m.closed = true
	var procs []Proc
	for _, r := range m.runs {
		if p := m.stopLocked(r, true); p != nil {
			procs = append(procs, p)
		}
	}
	m.mu.Unlock()
	for _, p := range procs {
		p.Kill()
	}
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		log.Printf("hooks: some hook runs did not end in time; they become interrupted at the next start")
	}
}

// Recover runs once at start, before the team: the runs left waiting / running by the previous
// process become interrupted and their tasks get the failed label. No hook fires.
func (m *Manager) Recover() error {
	runs, err := m.st.InterruptHookRuns()
	if err != nil {
		return err
	}
	last := map[int64]string{} // task -> the name of its last interrupted run (the runs come in id order)
	for _, r := range runs {
		last[r.TaskID] = r.HookName
		m.taskEvent(r.TaskID, fmt.Sprintf("Hook %s · interrupted", r.HookName))
	}
	for taskID, name := range last {
		if err := m.st.SetTaskHookFailed(taskID, name); err != nil {
			log.Printf("hooks: task %d: %v", taskID, err)
		}
	}
	return nil
}

// View is the task's hooks state for the card and the modal.
func (m *Manager) View(taskID int64) TaskHooks {
	m.mu.Lock()
	var v TaskHooks
	if ts := m.tasks[taskID]; ts != nil && len(ts.queue) > 0 {
		v.HeldColumn = ts.queue[0].from
	}
	var mine []*liveRun
	for _, r := range m.runs {
		if r.run.TaskID == taskID {
			mine = append(mine, r)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].run.ID < mine[j].run.ID })
	var running *liveRun
	for _, r := range mine {
		switch r.state {
		case statePending, stateQueued:
			if !r.stopReq {
				v.Waiting = append(v.Waiting, r.run.HookName)
			}
		case stateStarting, stateRunning:
			if running == nil {
				running = r
			}
		}
	}
	var copyRun store.HookRun
	if running != nil {
		copyRun = running.run
	}
	m.mu.Unlock()
	if running != nil {
		copyRun.Output = running.out.text() // output has its own lock
		v.Running = &copyRun
	}
	return v
}

// LiveOutput is the output so far of a run that is starting or running now; false for any other run
// (a finished run's output is in the store). The task's runs list uses it for the runs the store has no output for yet.
func (m *Manager) LiveOutput(runID int64) (string, bool) {
	m.mu.Lock()
	r := m.runs[runID]
	var out *output
	if r != nil && (r.state == stateStarting || r.state == stateRunning) {
		out = r.out
	}
	m.mu.Unlock()
	if out == nil {
		return "", false
	}
	return out.text(), true // output has its own lock
}
