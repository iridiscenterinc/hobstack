package team

import "hobstack/internal/store"

// HookSink receives the task events project hooks react to (internal/hooks); nil = no hooks.
type HookSink interface {
	Moved(task store.Task, from, to string) // board column keys; called after the save, under t.work
	Event(task store.Task, event string)    // task_created, report_sent, sent_back, needs_you, run_failed
	Held(taskID int64) bool                 // a before-move hook is holding the task
	StopTask(taskID int64)                  // Stop task / Delete: the task's hooks stop, its queued moves are dropped
}

// HookNotifier is what the hooks manager gets as its Notifier (hooks.Notifier). It never takes t.work:
// the manager calls it from inside Moved / Event (which run under t.work) and from its goroutines.
type HookNotifier struct{ t *Team }

// HookNotifier returns the adapter for hooks.New.
func (t *Team) HookNotifier() *HookNotifier { return &HookNotifier{t} }

// NoteOnTask leaves the task's current assignee a note on the task and wakes it.
func (n *HookNotifier) NoteOnTask(task store.Task, text string) error {
	cur, err := n.t.st.GetTask(task.ID) // the assignee may have changed since the hook fired
	if err != nil {
		return err
	}
	if err := n.t.noteOnTask(cur, cur.AssigneeID, text); err != nil {
		return err
	}
	n.t.Kick(cur.ProjectID)
	return nil
}

// Kick asks the team to look at the project again (a hold ended).
func (n *HookNotifier) Kick(projectID int64) { n.t.Kick(projectID) }

// isHeld: a before-move hook holds the task; the team starts nothing on it.
func (t *Team) isHeld(taskID int64) bool { return t.hooks != nil && t.hooks.Held(taskID) }

// holdError refuses a new move on a held task (the entry points of moves check it, not the
// follow-ups inside one operation).
func (t *Team) holdError(task store.Task) error {
	if t.isHeld(task.ID) {
		return MoveError("a hook is running on " + task.Ref())
	}
	return nil
}

// stopHooks stops the task's hooks (Stop task, Delete), before the task's own save.
func (t *Team) stopHooks(taskID int64) {
	if t.hooks != nil {
		t.hooks.StopTask(taskID)
	}
}

// SetHooks plugs the hooks manager in (nil = none).
func (t *Team) SetHooks(h HookSink) { t.hooks = h }

// hookEvent tells the hooks about a task event (task_created, report_sent, sent_back, needs_you,
// run_failed). task is the saved value. Called with t.work held; the sink never calls back into team.
func (t *Team) hookEvent(task store.Task, event string) {
	if t.hooks != nil {
		t.hooks.Event(task, event)
	}
}

// saveTask is the only way team saves a task. It compares the board column of the
// stored row with the new one and tells the hooks when the task changed column.
func (t *Team) saveTask(task *store.Task) error {
	var from string
	var stages []store.Stage
	var before store.Task // the stored row, when the hooks are on and it exists
	var hadBefore bool
	if t.hooks != nil {
		// The stored row is the "before"; read it on every save, it is cheap.
		if old, err := t.st.GetTask(task.ID); err == nil {
			stages, _ = t.st.ListStages(task.ProjectID)
			from = store.BoardColumn(old, stages)
			before, hadBefore = old, true
		}
	}
	if err := t.st.SaveTask(task); err != nil {
		return err
	}
	if t.hooks != nil && from != "" {
		if to := store.BoardColumn(*task, stages); to != "" && to != from {
			t.hooks.Moved(*task, from, to)
		}
	}
	if t.hooks != nil && hadBefore {
		t.hookNeedsYou(before, *task)
	}
	return nil
}

// hookNeedsYou fires needs_you once per opening: the task just became blocked, or it just
// reached the lead's review with nobody to decide it (the user decides). A save that
// keeps the task blocked / waiting does not fire again.
func (t *Team) hookNeedsYou(before, now store.Task) {
	switch {
	case now.Status == store.StatusBlocked && before.Status != store.StatusBlocked:
		t.hookEvent(now, store.HookNeedsYou)
	case now.Status == store.StatusReview && now.ReviewStage == store.StageLead &&
		!(before.Status == store.StatusReview && before.ReviewStage == store.StageLead):
		agents, err := t.st.ListAgents(now.ProjectID)
		if err == nil && t.UserDecides(now, agents, t.autonomyOf(now.ProjectID)) {
			t.hookEvent(now, store.HookNeedsYou)
		}
	}
}
