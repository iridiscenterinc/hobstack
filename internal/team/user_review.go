package team

import (
	"log"
	"slices"

	"hobstack/internal/store"
)

// treeCode: the code files changed on the task and on its sub-tasks (task_changes, any tool), sorted and distinct;
// nil when none. A root that delegated the work changed nothing itself, so its own run is not enough to tell.
func (t *Team) treeCode(taskID int64) []string {
	tree, err := t.st.TaskTree(taskID)
	if err != nil {
		log.Printf("task %d: work tree: %v", taskID, err)
		return nil
	}
	var out []string
	for _, tk := range tree {
		changes, err := t.st.ListTaskChanges(tk.ID)
		if err != nil {
			log.Printf("%s: changes: %v", tk.Ref(), err)
			continue
		}
		for _, c := range changes {
			if c.Path != "" && isCodeFile(c.Path) && !slices.Contains(out, c.Path) {
				out = append(out, c.Path)
			}
		}
	}
	slices.Sort(out)
	return out
}

// codeForUser: a root's own task (start_task without a request, a question's answer; ownRootTask) is accepted
// automatically, unless its work, sub-tasks included, changed code: then it goes to the user for review, like a task
// from the board (it becomes ByUser, so every path after it, reviewer included, ends with the user). Returns true when
// it changed the task (the caller saves it). Full autonomy is decided before (autoDone), so it is not affected.
func (t *Team) codeForUser(task *store.Task, assignee store.Agent) bool {
	if !ownRootTask(*task, assignee) || len(t.treeCode(task.ID)) == 0 {
		return false
	}
	task.ByUser = true
	return true
}

// codeForUserText: the history line when a root's own task goes to the user because its work changed code.
const codeForUserText = "Goes to you for review: the work changed code"
