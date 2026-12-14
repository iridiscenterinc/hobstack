package team

import "hobstack/internal/store"

// HookSink receives the task events project hooks react to (internal/hooks); nil = no hooks.
type HookSink interface {
	Moved(task store.Task, from, to string) // board column keys; called after the save, under t.work
	Event(task store.Task, event string)    // task_created, report_sent, sent_back, needs_you, run_failed
	Held(taskID int64) bool                 // a before-move hook is holding the task
}

// SetHooks plugs the hooks manager in (nil = none).
func (t *Team) SetHooks(h HookSink) { t.hooks = h }

// saveTask is the only way team saves a task. It compares the board column of the
// stored row with the new one and tells the hooks when the task changed column.
func (t *Team) saveTask(task *store.Task) error {
	var from string
	var stages []store.Stage
	if t.hooks != nil {
		// The stored row is the "before"; read it on every save, it is cheap.
		if old, err := t.st.GetTask(task.ID); err == nil {
			stages, _ = t.st.ListStages(task.ProjectID)
			from = store.BoardColumn(old, stages)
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
	return nil
}
