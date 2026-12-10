package team

import (
	"strings"
	"testing"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// the root asks in chat (no task) while it also has a decision to make; the user's answer creates a task
func (f *fixture) rootChatQuestion(t *testing.T) (store.Task, string) {
	t.Helper()
	f.task(t, "To decide", f.rook, store.StatusReview) // the lead decides it: Reconcile starts the lead first
	q := store.Question{ProjectID: f.p.ID, AgentID: f.lead.ID, RunID: "r", Text: "Pin nginx in dev too?"}
	if err := f.st.AddQuestion(&q); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.AnswerQuestion(q.ID, "yes, pin it in dev"); err != nil {
		t.Fatal(err)
	}
	q, err := f.st.GetQuestion(q.ID)
	if err != nil || q.TaskID == nil {
		t.Fatalf("the answer should create a task: %+v %v", q, err)
	}
	task, err := f.st.GetTask(*q.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	return task, "yes, pin it in dev"
}

// without a session per task, the answer still goes into the run of the task it created, not into a chat run
// started first for the root's other decision
func TestAnswerGoesToItsTaskRunWithoutTaskSessions(t *testing.T) {
	f := setup(t)
	task, answer := f.rootChatQuestion(t)
	mustReconcile(t, f)
	for _, s := range f.fs.specs {
		if strings.Contains(s.Prompt, answer) && !strings.Contains(s.Prompt, "Task "+task.Ref()) {
			t.Fatalf("the answer went into a run that is not on %s:\n%s", task.Ref(), s.Prompt)
		}
	}
	for n := 0; n < 3 && !strings.Contains(f.fs.last(t, f.lead).Prompt, "Task "+task.Ref()); n++ {
		f.fs.finish(f.fs.last(t, f.lead).ID, runner.Outcome{Status: store.RunDone})
		mustReconcile(t, f)
	}
	if run := f.fs.last(t, f.lead); !strings.Contains(run.Prompt, answer) {
		t.Fatalf("the run on %s carries the answer:\n%s", task.Ref(), run.Prompt)
	}
}

// a task created from the user's answer to the root closes by itself after the root's run, like the root's own task
func TestRootQuestionTaskClosesItself(t *testing.T) {
	f := setup(t)
	task, _ := f.rootChatQuestion(t)
	if task.ByUser {
		t.Fatalf("a root's question task is the root's own work, not a board task: %+v", task)
	}
	mustReconcile(t, f)
	for n := 0; n < 3 && !strings.Contains(f.fs.last(t, f.lead).Prompt, "Task "+task.Ref()); n++ {
		f.fs.finish(f.fs.last(t, f.lead).ID, runner.Outcome{Status: store.RunDone})
		mustReconcile(t, f)
	}
	f.fs.finish(f.fs.last(t, f.lead).ID, runner.Outcome{Status: store.RunDone, Result: "Pinned in dev."})
	if got := taskStatus(t, f, task.ID); got != store.StatusDone {
		t.Fatalf("%s = %s, want Done", task.Ref(), got)
	}
}

// a worker's question task keeps today's rule: the user decides at the end
func TestWorkerQuestionTaskStaysByUser(t *testing.T) {
	f := setup(t)
	q := store.Question{ProjectID: f.p.ID, AgentID: f.rook.ID, RunID: "r", Text: "Which table?"}
	if err := f.st.AddQuestion(&q); err != nil {
		t.Fatal(err)
	}
	if err := f.tm.AnswerQuestion(q.ID, "contact_leads"); err != nil {
		t.Fatal(err)
	}
	q, _ = f.st.GetQuestion(q.ID)
	task, err := f.st.GetTask(*q.TaskID)
	if err != nil || !task.ByUser {
		t.Fatalf("%+v %v", task, err)
	}
}
