package hooks

// Running commands: the chain of one firing, the per-project slots, starting / stopping a
// process and recording its end. All of it runs in the chain goroutines started by startChain.

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"hobstack/internal/store"
)

// errNoFolder: the run fails with "could not start: project folder not found" (commandEnv gave no folder).
var errNoFolder = errors.New("project folder not found")

// commandEnv returns the folder a command of the task runs in and its environment: the process
// environment plus the HOBSTACK_* variables (FROM / TO only for move events). The folder is ""
// when the project cannot be read or has no folders; execute then fails the run.
func (m *Manager) commandEnv(task store.Task, event, from, to string) (string, []string) {
	p, err := m.st.GetProject(task.ProjectID)
	if err != nil {
		log.Printf("hooks: project %d: %v", task.ProjectID, err)
	}
	agent, _ := m.assignee(task) // the zero Agent when none: no name, the first folder
	env := append(os.Environ(),
		"HOBSTACK_PROJECT="+strconv.FormatInt(task.ProjectID, 10),
		"HOBSTACK_PROJECT_NAME="+p.Name,
		"HOBSTACK_TASK="+task.Ref(),
		"HOBSTACK_TASK_ID="+strconv.FormatInt(task.ID, 10),
		"HOBSTACK_TASK_TITLE="+task.Title,
		"HOBSTACK_AGENT="+agent.Name,
		"HOBSTACK_EVENT="+event,
	)
	if event == store.HookBeforeMove || event == store.HookEnteredColumn {
		stages, _ := m.st.ListStages(task.ProjectID)
		env = append(env, "HOBSTACK_FROM="+store.ColumnLabel(from, stages), "HOBSTACK_TO="+store.ColumnLabel(to, stages))
	}
	return store.HomeFolder(agent, p.Folders).Path, env
}

// startChain records a waiting run per command and runs them one after another in a goroutine,
// then calls onDone (in that goroutine). It returns false, and never calls onDone, when nothing
// was started (no commands, KillAll happened, or no run could be recorded).
func (m *Manager) startChain(task store.Task, event, from, to string, commands []store.Hook, tr *transition, onDone func()) bool {
	if len(commands) == 0 {
		return false
	}
	dir, env := m.commandEnv(task, event, from, to)
	var chain []*liveRun
	for _, h := range commands {
		r := &liveRun{command: h.Text, dir: dir, env: env, trans: tr, wake: make(chan struct{}),
			run: store.HookRun{ProjectID: task.ProjectID, TaskID: task.ID, HookID: h.ID, HookName: h.Name,
				Event: event, FromCol: from, ToCol: to, Status: store.HookStatusWaiting}}
		if err := m.st.CreateHookRun(&r.run); err != nil {
			log.Printf("hooks: task %d: record run: %v", task.ID, err)
			continue
		}
		pid, tid, rid := task.ProjectID, task.ID, r.run.ID
		r.out = newOutput(func(chunk string) {
			m.emit(pid, "hook", map[string]any{"taskId": tid, "runId": rid, "chunk": chunk})
		})
		chain = append(chain, r)
	}
	m.mu.Lock()
	if m.closed || len(chain) == 0 {
		m.mu.Unlock()
		for _, r := range chain { // recorded just before KillAll: they never ran
			m.st.FinishHookRun(r.run.ID, store.HookStatusInterrupted, nil, "")
		}
		return false
	}
	for _, r := range chain {
		m.runs[r.run.ID] = r
	}
	m.wg.Add(1)
	m.mu.Unlock()
	m.statusChanged(task.ProjectID, task.ID)

	go func() {
		defer m.wg.Done()
		for _, r := range chain {
			m.runOne(r)
		}
		if onDone != nil {
			onDone()
		}
	}()
	return true
}

// runOne waits for a slot, runs the command and records its end.
func (m *Manager) runOne(r *liveRun) {
	var code int
	var startErr, waitErr error
	ran := false
	if m.acquire(r) {
		ran = true
		code, startErr, waitErr = m.execute(r)
		m.release(r.run.ProjectID)
	}
	m.finish(r, ran, code, startErr, waitErr)
}

// acquire takes one of the project's slots, waiting in order when all are busy. It returns
// false when the run was stopped before it could start.
func (m *Manager) acquire(r *liveRun) bool {
	pid := r.run.ProjectID
	m.mu.Lock()
	if r.stopReq {
		r.state = stateEnded
		m.mu.Unlock()
		return false
	}
	if m.busy[pid] < MaxRunning && len(m.queue[pid]) == 0 {
		m.busy[pid]++
		r.state = stateStarting
		m.mu.Unlock()
		return true
	}
	r.state = stateQueued
	m.queue[pid] = append(m.queue[pid], r)
	m.mu.Unlock()

	<-r.wake // release() gave it a slot, or stopLocked() took it out of the queue
	m.mu.Lock()
	defer m.mu.Unlock()
	return r.state == stateStarting
}

// release frees a slot and hands it to the first queued run.
func (m *Manager) release(pid int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.busy[pid]--
	if q := m.queue[pid]; len(q) > 0 {
		next := q[0]
		m.queue[pid] = q[1:]
		m.busy[pid]++
		next.state = stateStarting
		close(next.wake)
	}
}

// execute marks the run running, starts the process and waits for it.
func (m *Manager) execute(r *liveRun) (code int, startErr, waitErr error) {
	if err := m.st.SetHookRunRunning(r.run.ID); err != nil {
		log.Printf("hooks: run %d: %v", r.run.ID, err)
	}
	m.mu.Lock()
	r.run.Status, r.run.StartedAt = store.HookStatusRunning, time.Now().UTC()
	stop := r.stopReq
	m.mu.Unlock()
	m.statusChanged(r.run.ProjectID, r.run.TaskID)
	if stop { // stopped between getting the slot and starting
		return -1, nil, nil
	}

	if r.dir == "" { // the project or its folders could not be read: never run in HobStack's own folder
		return -1, errNoFolder, nil
	}
	p, err := m.ex.Start(r.dir, r.env, r.command, r.out)
	if err != nil {
		return -1, err, nil
	}
	m.mu.Lock()
	r.proc, r.state = p, stateRunning
	stop = r.stopReq
	m.mu.Unlock()
	if stop { // stopped while starting
		p.Kill()
	}
	code, waitErr = p.Wait()
	return code, nil, waitErr
}

// finish records the run's end: the row, the task event, the failed label, then the page.
func (m *Manager) finish(r *liveRun, ran bool, code int, startErr, waitErr error) {
	m.mu.Lock()
	stopped, interrupted := r.stopReq, r.interrupt
	m.mu.Unlock()

	var status, how string
	var exit *int
	switch {
	case interrupted:
		status, how = store.HookStatusInterrupted, "interrupted"
	case stopped:
		status, how = store.HookStatusStopped, "stopped"
	case startErr != nil:
		status, how = store.HookStatusFailed, "could not start"
		r.out.Write([]byte("could not start: " + startErr.Error() + "\n"))
	case waitErr != nil:
		status, how = store.HookStatusFailed, "failed"
		r.out.Write([]byte(waitErr.Error() + "\n"))
	default:
		exit = &code
		status, how = store.HookStatusDone, fmt.Sprintf("exit %d", code)
		if code != 0 {
			status = store.HookStatusFailed
		}
	}
	r.out.flush() // the last chunk goes before the status change

	if err := m.st.FinishHookRun(r.run.ID, status, exit, r.out.text()); err != nil {
		log.Printf("hooks: run %d: %v", r.run.ID, err)
	}
	var took time.Duration
	if ran {
		took = time.Since(r.run.StartedAt)
	}
	m.taskEvent(r.run.TaskID, fmt.Sprintf("Hook %s · %s · %s", r.run.HookName, how, formatDuration(took)))

	failed := status != store.HookStatusDone
	m.mu.Lock()
	delete(m.runs, r.run.ID)
	// A before-move failure of a live transition is kept for its end (the label is cleared then set);
	// any other failure sets the label now.
	inTransition := r.trans != nil && m.transitionLive(r.run.TaskID, r.trans)
	if failed && inTransition {
		r.trans.failed = r.run.HookName
	}
	m.mu.Unlock()
	if failed && !inTransition {
		if err := m.st.SetTaskHookFailed(r.run.TaskID, r.run.HookName); err != nil {
			log.Printf("hooks: task %d: %v", r.run.TaskID, err)
		}
	}
	m.statusChanged(r.run.ProjectID, r.run.TaskID)
	if m.finished != nil {
		m.finished <- r.run.ID
	}
}

// formatDuration: "12s", "3m 12s", "1h 5m".
func formatDuration(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, (s%3600)/60)
}

// stopLocked asks a live run to end; it returns the process to kill (nil = nothing runs yet).
// m.mu must be held; the caller kills the process after unlocking.
func (m *Manager) stopLocked(r *liveRun, interrupt bool) Proc {
	r.stopReq = true
	r.interrupt = r.interrupt || interrupt
	switch r.state {
	case stateQueued: // take it out of the slot queue and wake its chain
		q := m.queue[r.run.ProjectID]
		for i, x := range q {
			if x == r {
				m.queue[r.run.ProjectID] = append(q[:i:i], q[i+1:]...)
				break
			}
		}
		r.state = stateEnded
		close(r.wake)
	case stateRunning:
		return r.proc
	}
	// pending / starting: the chain sees stopReq before starting it
	return nil
}
