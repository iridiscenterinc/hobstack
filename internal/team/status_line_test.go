package team

import (
	"testing"

	"hobstack/internal/store"
)

// one case per rule of the status line, in the spec's order
func TestStatusRules(t *testing.T) {
	limit := "You've hit your 5-hour limit · resets 7pm (Europe/Bucharest)"
	cases := []struct {
		name string
		f    StatusFacts
		want StatusLine
	}{
		{"archived", StatusFacts{Status: "archived", Archived: true}, StatusLine{}},
		{"run stopped", StatusFacts{Status: "review", ReviewStage: "lead", Lead: "Atlas", RunError: limit},
			StatusLine{"warn", "Run stopped: " + limit}},
		{"run stopped, blocked", StatusFacts{Status: "blocked", RunError: limit},
			StatusLine{"warn", "Run stopped: " + limit + " · your call"}},
		{"run stopped, first sentence", StatusFacts{Status: "queued", Assignee: "Rook", RunError: "API Error: Can't reach the API server. Check DNS.\nmore"},
			StatusLine{"warn", "Run stopped: API Error: Can't reach the API server."}},
		{"other run error is ignored", StatusFacts{Status: "queued", Assignee: "Rook", RunError: "signal: segmentation fault"},
			StatusLine{"neutral", "Queued for Rook"}},
		{"done ignores the run error", StatusFacts{Status: "done", RunError: limit, AcceptedBy: "you"},
			StatusLine{"done", "Done · accepted by you"}},
		{"question", StatusFacts{Status: "in_progress", Assignee: "Rook", QuestionOpen: true}, StatusLine{"you", "Waiting for your answer"}},
		{"access", StatusFacts{Status: "in_progress", Assignee: "Rook", AccessOpen: true}, StatusLine{"you", "Waiting for your approval"}},
		{"blocked command", StatusFacts{Status: "in_progress", Assignee: "Rook", AccessOpen: true, NeedsCommand: "docker"}, StatusLine{"you", `Can't go on without "docker", blocked in this project`}},
		{"user decides", StatusFacts{Status: "review", ReviewStage: "lead", UserDecides: true}, StatusLine{"you", "Waiting for your decision"}},
		{"blocked", StatusFacts{Status: "blocked", SendBacks: 3}, StatusLine{"you", "Blocked — your call · sent back 3×"}},
		{"stopped", StatusFacts{Status: "queued", Stopped: true, Assignee: "Rook"}, StatusLine{"neutral", "Stopped by you"}},
		{"subtasks", StatusFacts{Status: "in_progress", Assignee: "Atlas", OpenSubtasks: []string{"T-1", "T-2", "T-3", "T-4", "T-5"}},
			StatusLine{"waiting", "Waiting for T-1, T-2, T-3 +2"}},
		{"other project", StatusFacts{Status: "in_progress", Assignee: "Atlas", WaitingProjects: []string{"Site"}},
			StatusLine{"waiting", "Waiting for Site"}},
		{"working", StatusFacts{Status: "in_progress", Assignee: "Rook", Working: true}, StatusLine{"working", "Rook is working"}},
		{"turn", StatusFacts{Status: "in_progress", Assignee: "Rook"}, StatusLine{"neutral", "Rook's turn"}},
		{"queued busy", StatusFacts{Status: "queued", Assignee: "Rook", BusyOn: "T-7", SendBacks: 2},
			StatusLine{"neutral", "Queued for Rook after T-7 · sent back 2×"}},
		{"reviewer", StatusFacts{Status: "review", ReviewStage: "reviewer", Reviewer: "Vera"}, StatusLine{"waiting", "With Vera for review"}},
		{"lead", StatusFacts{Status: "review", ReviewStage: "lead", Lead: "Atlas"}, StatusLine{"waiting", "Waiting for Atlas"}},
		{"done", StatusFacts{Status: "done", AcceptedBy: "Atlas", SendBacks: 1}, StatusLine{"done", "Done · accepted by Atlas"}},
		{"done, automatic", StatusFacts{Status: "done", AutoAccepted: true}, StatusLine{"done", "Done · accepted automatically"}},
		{"done, unknown", StatusFacts{Status: "done"}, StatusLine{"done", "Done"}},
		{"hook failed", StatusFacts{Status: "queued", Assignee: "Rook", SendBacks: 1, HookFailed: "lint"},
			StatusLine{"neutral", "Queued for Rook · sent back 1× · hook lint failed"}},
		{"hook failed, done", StatusFacts{Status: "done", HookFailed: "lint"}, StatusLine{"done", "Done · hook lint failed"}},
	}
	for _, c := range cases {
		if got := Status(c.f); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

// a task in review with no creator (a worker's own start_task) names the agent that actually decides: its boss
func TestTaskStatusNamesDecider(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Own task", f.rook, store.StatusReview)
	task.CreatorID = nil
	if err := f.st.SaveTask(&task); err != nil {
		t.Fatal(err)
	}
	got, err := f.tm.TaskStatus(task, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := (StatusLine{"waiting", "Waiting for " + f.lead.Name}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// a Done task's acceptance comes from the events the caller already read (no second read of the history)
func TestTaskStatusUsesGivenEvents(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Done one", f.rook, store.StatusDone)
	events := []store.TaskEvent{{TaskID: task.ID, Kind: "accepted", Actor: "Atlas"}}
	got, err := f.tm.TaskStatus(task, events)
	if err != nil {
		t.Fatal(err)
	}
	if want := (StatusLine{"done", "Done · accepted by Atlas"}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
