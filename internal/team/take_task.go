package team

import (
	"errors"
	"fmt"
	"strings"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// TakeTask is the take_task tool: in a chat run started by the user's message, the agent starts work on a task that
// already exists (e.g. T-9 imported from Jira into a stage column), instead of making a new one with start_task.
// The task leaves its stage, goes to the agent's Queued and becomes the user's (ByUser): the user reviews it at the end.
// Only tasks assigned to the agent or to nobody, and not already finished.
func (t *Team) TakeTask(c mcp.Caller, ref string) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	if c.TaskID != 0 {
		return "", errors.New("you are already working on a task; take_task is for chat, when the user asks you to start one")
	}
	if strings.TrimSpace(ref) == "" {
		return "", errors.New(`say which task: take_task(task: "T-9")`)
	}
	if _, fromChat := t.requestOf(c.AgentID, c.RunID); !fromChat {
		return "", errors.New("take_task works only when the user asks you for it in chat")
	}
	a, err := t.st.GetAgent(c.AgentID)
	if err != nil {
		return "", errors.New("your agent no longer exists")
	}
	task, err := t.findTask(c.ProjectID, ref)
	if err != nil {
		return "", err
	}
	if err := t.holdError(task); err != nil {
		return "", err
	}
	switch task.Status {
	case store.StatusArchived:
		return "", fmt.Errorf("%s was deleted by the user", task.Ref())
	case store.StatusDone:
		return "", fmt.Errorf("%s is already Done: start a follow-up with start_task and continues %q", task.Ref(), task.Ref())
	case store.StatusReview:
		return "", fmt.Errorf("%s is in Review, waiting for a decision; it cannot be started again now", task.Ref())
	case store.StatusInProgress:
		if task.AssigneeID == a.ID {
			return "", fmt.Errorf("%s is already in progress with you", task.Ref())
		}
	}
	if task.AssigneeID != 0 && task.AssigneeID != a.ID {
		other := "another agent"
		if o, err := t.st.GetAgent(task.AssigneeID); err == nil {
			other = o.Name
		}
		return "", fmt.Errorf("%s is assigned to %s; give the work to your team with create_task, or ask the user to assign it to you", task.Ref(), other)
	}
	if task.Status == store.StatusInProgress {
		return "", fmt.Errorf("%s is already in progress", task.Ref())
	}
	from := ""
	if task.StageID != nil {
		from = " (out of its column)"
	}
	task.AssigneeID = a.ID
	task.Status, task.ReviewStage, task.StageID, task.ViaStages, task.Stopped = store.StatusQueued, store.StageNone, nil, false, false
	task.ByUser = true // the user asked for it: they review the result
	if err := t.saveTask(&task); err != nil {
		return "", err
	}
	t.recordRequest(c, task, a.Name)
	t.taskEvent(task, "taken", a.Name, fmt.Sprintf("%s took it at your request%s", a.Name, from))
	t.note(c.ProjectID, a.ID, fmt.Sprintf("Took %s: %s", task.Ref(), task.Title), true)
	t.emit(c.ProjectID, "task", task)
	t.Kick(c.ProjectID)
	if p, err := t.st.GetProject(c.ProjectID); err == nil && p.Paused {
		return fmt.Sprintf("Took %s. The team is stopped: it starts when the user clicks Start team. Tell the user, then stop.", task.Ref()), nil
	}
	return fmt.Sprintf("Took %s. Stop now; the work continues in the task, and the user reviews it at the end.", task.Ref()), nil
}
