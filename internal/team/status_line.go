package team

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// StatusLine: the one line at the top of the task modal that says where the task stands and why.
// Tone: neutral | working | waiting | you | warn | done (the UI colors it).
type StatusLine struct {
	Tone string `json:"tone"`
	Text string `json:"text"`
}

// StatusFacts: what HobStack knows for certain about a task, gathered by TaskStatus.
type StatusFacts struct {
	Status, ReviewStage string
	Stopped, Archived   bool
	SendBacks           int
	Assignee            string // the assignee's name
	Reviewer, Lead      string // who checks it now (review stage reviewer / lead)
	Working             bool   // a run on this task is running
	QuestionOpen        bool   // an open ask_user question on the task
	AccessOpen          bool   // an open access request of the assignee on the task
	NeedsCommand        string // AccessOpen on a need_command card: the blocked prefix the task cannot do without
	UserDecides         bool   // in review / blocked and the user decides
	RunError            string // the error of the latest run on the task ("" = none or it ended well)
	OpenSubtasks        []string
	WaitingProjects     []string // linked projects that still owe work asked for from this task
	BusyOn              string   // queued: the task the assignee is working on now (T-N)
	AcceptedBy          string   // done: "you", an agent's name or "" when unknown
	HookFailed          string   // the name of the project hook whose command failed on the task ("" = none)
	AutoAccepted        bool     // done: HobStack accepted it by itself (a root's own task, auto-accept)
}

// Status applies the rules in order; the first that matches wins. It never guesses: without a known
// reason it says the plain state.
func Status(f StatusFacts) StatusLine {
	if f.Archived || f.Status == store.StatusArchived {
		return StatusLine{}
	}
	done := f.Status == store.StatusDone
	needsUser := f.Status == store.StatusBlocked || f.UserDecides || f.QuestionOpen || f.AccessOpen
	var l StatusLine
	switch {
	case !done && f.RunError != "" && runner.IsAccountError(f.RunError):
		l = StatusLine{"warn", "Run stopped: " + firstSentence(f.RunError)}
		if needsUser {
			l.Text += " · your call"
		}
	case f.QuestionOpen:
		l = StatusLine{"you", "Waiting for your answer"}
	case f.AccessOpen && f.NeedsCommand != "":
		l = StatusLine{"you", fmt.Sprintf("Can't go on without %q, blocked in this project", f.NeedsCommand)}
	case f.AccessOpen:
		l = StatusLine{"you", "Waiting for your approval"}
	case f.UserDecides:
		l = StatusLine{"you", "Waiting for your decision"}
	case f.Status == store.StatusBlocked:
		l = StatusLine{"you", "Blocked — your call"}
	case f.Stopped:
		l = StatusLine{"neutral", "Stopped by you"}
	case len(f.OpenSubtasks) > 0:
		shown := f.OpenSubtasks
		more := ""
		if len(shown) > 3 {
			more = fmt.Sprintf(" +%d", len(shown)-3)
			shown = shown[:3]
		}
		l = StatusLine{"waiting", "Waiting for " + strings.Join(shown, ", ") + more}
	case len(f.WaitingProjects) > 0:
		l = StatusLine{"waiting", "Waiting for " + strings.Join(f.WaitingProjects, ", ")}
	case f.Status == store.StatusInProgress && f.Working:
		l = StatusLine{"working", f.Assignee + " is working"}
	case f.Status == store.StatusInProgress:
		l = StatusLine{"neutral", f.Assignee + "'s turn"}
	case f.Status == store.StatusQueued:
		l = StatusLine{"neutral", "Queued for " + f.Assignee}
		if f.BusyOn != "" {
			l.Text += " after " + f.BusyOn
		}
	case f.Status == store.StatusReview && f.ReviewStage == store.StageReviewer && f.Reviewer != "":
		l = StatusLine{"waiting", "With " + f.Reviewer + " for review"}
	case f.Status == store.StatusReview && f.Lead != "":
		l = StatusLine{"waiting", "Waiting for " + f.Lead}
	case f.Status == store.StatusReview:
		l = StatusLine{"waiting", "In review"}
	case done && f.AutoAccepted:
		l = StatusLine{"done", "Done · accepted automatically"}
	case done && f.AcceptedBy != "":
		l = StatusLine{"done", "Done · accepted by " + f.AcceptedBy}
	case done:
		l = StatusLine{"done", "Done"}
	default:
		l = StatusLine{"neutral", f.Status}
	}
	if f.SendBacks > 0 && !done {
		l.Text += fmt.Sprintf(" · sent back %d×", f.SendBacks)
	}
	if f.HookFailed != "" {
		l.Text += " · hook " + f.HookFailed + " failed"
	}
	return l
}

// firstSentence: the error up to the first ". " or line break (the dot kept), max 120 characters.
func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	if utf8.RuneCountInString(s) > 120 {
		s = string([]rune(s)[:119]) + "…"
	}
	return s
}

// TaskStatus gathers the facts about a task and returns its status line. events: the task's history as the
// caller already read it (only a Done task needs it, for who accepted it).
func (t *Team) TaskStatus(task store.Task, events []store.TaskEvent) (StatusLine, error) {
	p, err := t.st.GetProject(task.ProjectID)
	if err != nil {
		return StatusLine{}, err
	}
	agents, err := t.st.ListAgents(task.ProjectID)
	if err != nil {
		return StatusLine{}, err
	}
	f := StatusFacts{Status: task.Status, ReviewStage: task.ReviewStage, Stopped: task.Stopped,
		Archived: task.Status == store.StatusArchived, SendBacks: task.SendBacks, HookFailed: task.HookFailed,
		Working: t.WorkingOn(task.ID, task.AssigneeID), UserDecides: t.UserDecides(task, agents, p.Autonomy)}
	if a, ok := store.FindAgent(agents, task.AssigneeID); ok {
		f.Assignee = a.Name
		if a.ReviewerID != nil {
			if r, ok := store.FindAgent(agents, *a.ReviewerID); ok {
				f.Reviewer = r.Name
			}
		}
	}
	// the agent that decides now (the same rule as the board: creator, boss, stage lead...); 0 = nobody or the user
	if id := decisionOwnerIn(task, agents, p.Autonomy); id != 0 {
		if l, ok := store.FindAgent(agents, id); ok {
			f.Lead = l.Name
		}
	}
	if f.QuestionOpen, err = t.st.HasOpenQuestionForTask(task.ID); err != nil {
		return StatusLine{}, err
	}
	if f.AccessOpen, err = t.st.HasOpenAccessRequest(task.AssigneeID, task.ID); err != nil {
		return StatusLine{}, err
	}
	if f.AccessOpen {
		if f.NeedsCommand, err = t.st.OpenBlockedNeed(task.AssigneeID, task.ID); err != nil {
			return StatusLine{}, err
		}
	}
	if r, err := t.st.LastTaskRun(task.ID); err == nil && r.Status == store.RunFailed {
		f.RunError = r.Error
	}
	if task.Status != store.StatusDone {
		subs, err := t.st.Subtasks(task.ID)
		if err != nil {
			return StatusLine{}, err
		}
		for _, s := range subs {
			if s.Status != store.StatusDone {
				f.OpenSubtasks = append(f.OpenSubtasks, s.Ref())
			}
		}
		if f.WaitingProjects, err = t.st.OpenWorkRequestsFromTask(task.ID); err != nil {
			return StatusLine{}, err
		}
	}
	if task.Status == store.StatusQueued {
		f.BusyOn = t.busyOn(task)
	}
	if task.Status == store.StatusDone {
		for _, e := range events {
			// the latest acceptance wins (a reopened task can be accepted again by someone else)
			switch {
			case e.Kind == "user_accepted":
				f.AcceptedBy, f.AutoAccepted = "you", false
			case e.Kind == "accepted" && e.Actor == actorHobStack:
				f.AcceptedBy, f.AutoAccepted = "", true
			case e.Kind == "accepted":
				f.AcceptedBy, f.AutoAccepted = e.Actor, false
			}
		}
	}
	return Status(f), nil
}

// busyOn: the task the assignee of a queued task is running now (T-N), "" when it is free.
func (t *Team) busyOn(task store.Task) string {
	t.mu.Lock()
	ar, ok := t.active[task.AssigneeID]
	t.mu.Unlock()
	if !ok || ar.taskID == 0 || ar.taskID == task.ID {
		return ""
	}
	if other, err := t.st.GetTask(ar.taskID); err == nil {
		return other.Ref()
	}
	return ""
}
