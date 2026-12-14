package hooks

import (
	"log"

	"hobstack/internal/store"
)

// A transition is one column change of a task (Moved). Each task has a FIFO of them: the first
// one with before-move commands holds the task until they end; the next ones wait their turn, so
// a report accepted at once (In progress -> Review -> Done) shows each column in turn.

type transition struct {
	task     store.Task // the task as saved by the move
	from, to string     // board column keys
	commands []store.Hook
	notes    []store.Hook // before-move instructions, sent when the move completes
	started  bool
	failed   string // the name of the last failed / stopped / interrupted before-move command
}

// taskState is the transitions of one task.
type taskState struct {
	queue    []*transition // [0] is the current one; the task is held while the queue is not empty
	everHeld bool          // a hold happened since the queue was last empty (then the end kicks)
}

// Moved is called by the team after a task changed board column (under the team's lock): it
// queues the transition and, if nothing is in front of it, starts it. It never waits for a command.
func (m *Manager) Moved(task store.Task, from, to string) {
	if m.isClosed() {
		return
	}
	matches := func(h store.Hook) bool {
		return (h.FromCol == "" || h.FromCol == from) && (h.ToCol == "" || h.ToCol == to)
	}
	commands, notes := split(m.rulesFor(task.ProjectID, store.HookBeforeMove, matches))
	tr := &transition{task: task, from: from, to: to, commands: commands, notes: notes}

	m.mu.Lock()
	ts := m.tasks[task.ID]
	if ts == nil {
		ts = &taskState{}
		m.tasks[task.ID] = ts
	}
	ts.queue = append(ts.queue, tr)
	first := len(ts.queue) == 1
	m.mu.Unlock()
	if first {
		m.advance(task.ID)
	}
}

// advance starts the task's transitions in order: one with commands starts them and returns (its
// end calls advance again); one without completes at once and the loop goes on.
func (m *Manager) advance(taskID int64) {
	for {
		m.mu.Lock()
		ts := m.tasks[taskID]
		if ts == nil || len(ts.queue) == 0 || ts.queue[0].started {
			m.mu.Unlock()
			return
		}
		tr := ts.queue[0]
		tr.started = true
		hold := len(tr.commands) > 0 && !m.closed
		if hold {
			ts.everHeld = true
		}
		m.mu.Unlock()

		if hold {
			onDone := func() {
				m.complete(tr)
				m.advance(taskID)
			}
			if m.startChain(tr.task, store.HookBeforeMove, tr.from, tr.to, tr.commands, tr, onDone) {
				return
			}
		}
		m.complete(tr)
	}
}

// transitionLive: tr is still the task's current transition (not dropped by StopTask). m.mu held.
func (m *Manager) transitionLive(taskID int64, tr *transition) bool {
	ts := m.tasks[taskID]
	return ts != nil && len(ts.queue) > 0 && ts.queue[0] == tr
}

// complete ends a transition: the failed label (cleared, then set to the last failed before-move
// command), the instruction notes, the entered-column hooks of the new column; when it was the
// last one, the hold ends and the team is kicked.
func (m *Manager) complete(tr *transition) {
	taskID := tr.task.ID
	m.mu.Lock()
	if !m.transitionLive(taskID, tr) {
		m.mu.Unlock() // dropped by StopTask
		return
	}
	ts := m.tasks[taskID]
	ts.queue = ts.queue[1:]
	if m.closed {
		ts.queue = nil // after KillAll the moves still queued fire nothing (and do not clear the label)
	}
	last := len(ts.queue) == 0
	kick := last && ts.everHeld
	if last {
		ts.everHeld = false
		delete(m.tasks, taskID)
	}
	failed, closed := tr.failed, m.closed
	m.mu.Unlock()

	if err := m.st.SetTaskHookFailed(taskID, failed); err != nil {
		log.Printf("hooks: task %d: %v", taskID, err)
	}
	if !closed && m.stillIn(tr, last) {
		task := tr.task
		if fresh, err := m.st.GetTask(taskID); err == nil {
			task = fresh // the assignee once the task is in its new column
		}
		col := func(h store.Hook) bool { return h.Column == tr.to }
		commands, notes := split(m.rulesFor(task.ProjectID, store.HookEnteredColumn, col))
		m.instruct(task, append(append([]store.Hook{}, tr.notes...), notes...))
		m.startChain(task, store.HookEnteredColumn, tr.from, tr.to, commands, nil, nil)
	}
	if len(tr.commands) > 0 {
		m.statusChanged(tr.task.ProjectID, taskID)
	}
	if kick && !closed {
		m.n.Kick(tr.task.ProjectID)
	}
}

// stillIn: the task is still in the column the transition moved it to, so its entered-column hooks
// and the instruction notes may fire. With later moves queued the stored row is already ahead (each
// queued move started from tr.to), so it counts as entered. As the last one, the stored row must be in
// tr.to: a save that bypasses the hooks (Stop team's requeue, a restart) may have moved it meanwhile.
func (m *Manager) stillIn(tr *transition, last bool) bool {
	if !last {
		return true
	}
	fresh, err := m.st.GetTask(tr.task.ID)
	if err != nil {
		return false // deleted
	}
	stages, err := m.st.ListStages(fresh.ProjectID)
	if err != nil {
		log.Printf("hooks: task %d: %v", fresh.ID, err)
		return false
	}
	return store.BoardColumn(fresh, stages) == tr.to
}

// Held: a before-move hook is holding the task (the team starts nothing on it).
func (m *Manager) Held(taskID int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := m.tasks[taskID]
	return ts != nil && len(ts.queue) > 0
}

// StopTask is for Stop task and Delete: every hook of the task is stopped, its queued moves are
// dropped (their entered-column hooks do not run) and the hold ends at once.
func (m *Manager) StopTask(taskID int64) {
	m.mu.Lock()
	var projectID int64
	var procs []Proc
	for _, r := range m.runs {
		if r.run.TaskID == taskID {
			projectID = r.run.ProjectID
			if p := m.stopLocked(r, false); p != nil {
				procs = append(procs, p)
			}
		}
	}
	kick := false
	if ts := m.tasks[taskID]; ts != nil {
		if len(ts.queue) > 0 {
			projectID = ts.queue[0].task.ProjectID
		}
		kick = ts.everHeld
		delete(m.tasks, taskID) // the old chains' ends find no live transition (complete is a no-op)
	}
	closed := m.closed
	m.mu.Unlock()

	for _, p := range procs {
		p.Kill()
	}
	if projectID != 0 {
		m.statusChanged(projectID, taskID)
	}
	if kick && !closed {
		m.n.Kick(projectID)
	}
}
