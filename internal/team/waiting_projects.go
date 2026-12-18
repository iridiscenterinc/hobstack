package team

import (
	"fmt"
	"log"
	"strings"

	"hobstack/internal/store"
)

// Waiting on linked projects: a task whose agent asked a linked project for work (request_project_work, from a run
// on the task) waits In progress until every such request is delivered, dismissed or closed, like a parent waits for
// its subtasks. The requests' news reaches the task's run (noteOnTask), and the last one puts the task back in Queued.

// openProjectWork: the refs and projects of the work requests the task still waits for ("W-3 (Billing)").
func (t *Team) openProjectWork(taskID int64) ([]string, error) {
	all, err := t.st.WaitingOnByTaskID(taskID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(all))
	for _, w := range all {
		out = append(out, fmt.Sprintf("%s (%s)", w.Ref, w.ProjectName))
	}
	return out, nil
}

// tellRequester gives the requesting agent news about its work request. When the request came from a task the agent
// still has, the note goes to that task's run and, once nothing else is owed, the task goes back to the queue;
// otherwise it is a chat note, as before. With t.work held; kicks the requesting project.
func (t *Team) tellRequester(r store.ProjectRequest, text string) {
	if r.FromAgent == nil {
		return
	}
	defer t.Kick(r.FromProject)
	if r.FromTask != nil {
		task, err := t.st.GetTask(*r.FromTask)
		if err == nil && task.AssigneeID == *r.FromAgent && (task.Status == store.StatusInProgress || task.Status == store.StatusQueued) {
			if err := t.noteOnTask(task, *r.FromAgent, clip(text)); err != nil {
				log.Printf("%s: note to requester: %v", r.Ref(), err)
			}
			if err := t.resumeAfterProjects(task); err != nil {
				log.Printf("%s: resume %s: %v", r.Ref(), task.Ref(), err)
			}
			return
		}
	}
	if err := t.note(r.FromProject, *r.FromAgent, clip(text), false); err != nil {
		log.Printf("%s: note to requester: %v", r.Ref(), err)
	}
}

// resumeAfterProjects puts a task that waited on linked projects back in the queue once it waits for nothing else
// (no open work request, no unfinished subtask) and its agent is not working on it right now. With t.work held.
func (t *Team) resumeAfterProjects(task store.Task) error {
	if task.Status != store.StatusInProgress {
		return nil
	}
	if open, err := t.openProjectWork(task.ID); err != nil || len(open) > 0 {
		return err
	}
	subs, err := t.st.Subtasks(task.ID)
	if err != nil {
		return err
	}
	for _, s := range subs {
		if s.Status != store.StatusDone {
			return nil
		}
	}
	t.mu.Lock()
	ar, busy := t.active[task.AssigneeID]
	t.mu.Unlock()
	if busy && ar.taskID == task.ID {
		return nil // the end of this run decides
	}
	task.Status = store.StatusQueued
	if err := t.saveTask(&task); err != nil {
		return err
	}
	t.taskEvent(task, "requeued", actorHobStack, "The linked projects answered; back in the queue")
	t.emit(task.ProjectID, "task", task)
	return nil
}

// waitingProjectsNote: the run on the task ended while linked projects still owe work: the task stays In progress.
func (t *Team) waitingProjectsNote(task store.Task, agent store.Agent, open []string) error {
	list := strings.Join(open, ", ")
	t.taskEvent(task, "waiting_projects", agent.Name, "Waiting for linked projects: "+list)
	t.emit(task.ProjectID, "task", task)
	return t.note(task.ProjectID, agent.ID, fmt.Sprintf("%s is waiting for work from linked projects: %s. It continues when they deliver.", task.Ref(), list), true)
}
