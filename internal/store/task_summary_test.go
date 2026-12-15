package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCleanBrief(t *testing.T) {
	goal, items, err := CleanBrief("  Ship it ", []string{"a", " ", "b"}, true)
	if err != nil || goal != "Ship it" || !reflect.DeepEqual(items, []string{"a", "b"}) {
		t.Fatalf("got %q %q %v", goal, items, err)
	}
	cases := []struct {
		goal  string
		items []string
		want  string
	}{
		{"two\nlines", []string{"a"}, "goal"},
		{strings.Repeat("é", 121), []string{"a"}, "120"},
		{"ok", []string{"1", "2", "3", "4", "5", "6"}, "5"},
		{"ok", []string{strings.Repeat("x", 121)}, "120"},
		{"", nil, "goal"},
		{"ok", []string{" "}, "done_when"},
	}
	for _, c := range cases {
		if _, _, err := CleanBrief(c.goal, c.items, true); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("CleanBrief(%q, %q): %v, want an error with %q", c.goal, c.items, err, c.want)
		}
	}
	// not required (the user's board form): empty is fine, the limits still hold
	if g, items, err := CleanBrief("", nil, false); err != nil || g != "" || len(items) != 0 {
		t.Fatalf("optional: %q %q %v", g, items, err)
	}
	if _, _, err := CleanBrief("", []string{"1", "2", "3", "4", "5", "6"}, false); err == nil {
		t.Fatal("6 items must fail even when optional")
	}
}

func TestCleanReport(t *testing.T) {
	out, ver, nd, met, err := CleanReport(" Done ", []string{"go test", ""}, nil, []int{3, 1, 1}, 3, true)
	if err != nil || out != "Done" || !reflect.DeepEqual(ver, []string{"go test"}) || len(nd) != 0 || !reflect.DeepEqual(met, []int{1, 3}) {
		t.Fatalf("got %q %q %q %v %v", out, ver, nd, met, err)
	}
	cases := []struct {
		outcome  string
		met      []int
		doneWhen int
		want     string
	}{
		{"", nil, 0, "outcome"},
		{"a\nb", nil, 0, "outcome"},
		{strings.Repeat("x", 161), nil, 0, "160"},
		{"ok", []int{4}, 3, "met"},
		{"ok", []int{0}, 3, "met"},
		{"ok", []int{1}, 0, "met"},
	}
	for _, c := range cases {
		if _, _, _, _, err := CleanReport(c.outcome, nil, nil, c.met, c.doneWhen, true); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("CleanReport(%q, %v, %d): %v, want an error with %q", c.outcome, c.met, c.doneWhen, err, c.want)
		}
	}
	if _, _, _, _, err := CleanReport("ok", nil, []string{"1", "2", "3", "4", "5", "6"}, nil, 0, true); err == nil || !strings.Contains(err.Error(), "not_done") {
		t.Fatalf("6 not_done: %v", err)
	}
	if o, _, _, _, err := CleanReport("", nil, nil, nil, 0, false); err != nil || o != "" {
		t.Fatalf("optional outcome: %q %v", o, err)
	}
}

func TestTaskSummaryRoundTrip(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := Task{ProjectID: p.ID, Title: "A", AssigneeID: lead.ID, Goal: "Save the lead", DoneWhen: []string{"x", "y"}}
	if err := s.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(task.ID)
	if got.Goal != "Save the lead" || !reflect.DeepEqual(got.DoneWhen, []string{"x", "y"}) {
		t.Fatalf("brief: %+v", got)
	}
	got.Outcome, got.Verified, got.NotDone, got.DoneMet = "Saved", []string{"tinker"}, []string{"HTTP POST"}, []int{2}
	if err := s.SaveTask(&got); err != nil {
		t.Fatal(err)
	}
	again, _ := s.GetTask(task.ID)
	if again.Outcome != "Saved" || !reflect.DeepEqual(again.Verified, []string{"tinker"}) ||
		!reflect.DeepEqual(again.NotDone, []string{"HTTP POST"}) || !reflect.DeepEqual(again.DoneMet, []int{2}) {
		t.Fatalf("report: %+v", again)
	}
	// a task without a summary: empty, non-nil slices (the API never sends null)
	plain := Task{ProjectID: p.ID, Title: "B", AssigneeID: lead.ID}
	s.CreateTask(&plain)
	b, _ := s.GetTask(plain.ID)
	if b.DoneWhen == nil || b.Verified == nil || b.NotDone == nil || b.DoneMet == nil || b.Goal != "" {
		t.Fatalf("plain: %+v", b)
	}
	// saving it keeps the columns valid
	if err := s.SaveTask(&b); err != nil {
		t.Fatal(err)
	}
	if b2, err := s.GetTask(plain.ID); err != nil || b2.DoneMet == nil {
		t.Fatalf("plain after save: %+v %v", b2, err)
	}
}

func TestLastTaskRun(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := Task{ProjectID: p.ID, Title: "A", AssigneeID: lead.ID}
	s.CreateTask(&task)
	if _, err := s.LastTaskRun(task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no runs: %v", err)
	}
	for _, id := range []string{"r1", "r2"} {
		if err := s.CreateRun(&Run{ID: id, AgentID: lead.ID, TaskID: task.ID}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	s.FinishRun("r2", RunFailed, 0, "You've hit your 5-hour limit")
	r, err := s.LastTaskRun(task.ID)
	if err != nil || r.ID != "r2" || r.Error != "You've hit your 5-hour limit" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestOpenWorkRequestsFromTask(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	other := Project{Name: "Site", Goal: "g", Workdir: t.TempDir()}
	if _, err := s.CreateProject(&other); err != nil {
		t.Fatal(err)
	}
	task := Task{ProjectID: p.ID, Title: "A", AssigneeID: lead.ID}
	s.CreateTask(&task)
	open := ProjectRequest{Kind: RequestWork, FromProject: p.ID, FromAgent: &lead.ID, FromTask: &task.ID, ToProject: other.ID, Title: "W", Text: "t", Status: "pending"}
	done := ProjectRequest{Kind: RequestWork, FromProject: p.ID, FromAgent: &lead.ID, FromTask: &task.ID, ToProject: other.ID, Title: "W2", Text: "t", Status: "done"}
	for _, r := range []*ProjectRequest{&open, &done} {
		if err := s.AddProjectRequest(r); err != nil {
			t.Fatal(err)
		}
	}
	names, err := s.OpenWorkRequestsFromTask(task.ID)
	if err != nil || !reflect.DeepEqual(names, []string{"Site"}) {
		t.Fatalf("%q %v", names, err)
	}
}

// every problem comes back in one error, so the agent fixes all of them in one retry
func TestSummaryErrorsAllAtOnce(t *testing.T) {
	_, _, err := CleanBrief("", nil, true)
	if err == nil || !strings.Contains(err.Error(), "goal is required") || !strings.Contains(err.Error(), "done_when is required") {
		t.Fatalf("brief: %v", err)
	}
	_, _, _, _, err = CleanReport("", []string{"a", "b", "c", "d", "e", "f"}, []string{"two\nlines"}, []int{9}, 2, true)
	for _, want := range []string{"outcome is required", "verified has 6 items", "not_done item must be one line", "met: 9"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("report error %v: missing %q", err, want)
		}
	}
}

// how_it_works is saved with the task and read back; nil stays nil
func TestTaskHowItWorksRoundTrip(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := Task{ProjectID: p.ID, Title: "T", AssigneeID: lead.ID}
	if err := s.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetTask(task.ID); got.HowItWorks != nil {
		t.Fatalf("new task: %+v", got.HowItWorks)
	}
	task.HowItWorks = &HowItWorks{Flow: "A calls B.", Parts: []HowPart{{Name: "A", File: "a.go", Role: "starts"}}}
	if err := s.SaveTask(&task); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(task.ID)
	if got.HowItWorks == nil || got.HowItWorks.Flow != "A calls B." || len(got.HowItWorks.Parts) != 1 || got.HowItWorks.Parts[0] != (HowPart{Name: "A", File: "a.go", Role: "starts"}) {
		t.Fatalf("%+v", got.HowItWorks)
	}
}
