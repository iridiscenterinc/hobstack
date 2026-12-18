package store

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckHook(t *testing.T) {
	stages := []Stage{{ID: 7, Name: "QA"}}
	ok := Hook{Name: "n", Event: HookTaskCreated, Action: HookActionInstruction, Text: "do it", Enabled: true}
	valid := []Hook{
		ok,
		{Name: "n", Event: HookPreToolUse, Matcher: "Bash", Action: HookActionCommand, Text: "echo hi"},
		{Name: "n", Event: HookBeforeMove, FromCol: "queued", ToCol: "stage:7", Action: HookActionInstruction, Text: "x"},
		{Name: "n", Event: HookEnteredColumn, Column: "done", Action: HookActionCommand, Text: "x"},
	}
	for i, h := range valid {
		if err := CheckHook(h, stages); err != nil {
			t.Errorf("valid %d: %v", i, err)
		}
	}
	cases := []struct {
		name string
		mod  func(h *Hook)
		want string
	}{
		{"empty name", func(h *Hook) { h.Name = " " }, "name"},
		{"long name", func(h *Hook) { h.Name = strings.Repeat("a", 61) }, "name"},
		{"bad event", func(h *Hook) { h.Event = "nope" }, "event"},
		{"bad action", func(h *Hook) { h.Action = "nope" }, "action"},
		{"instruction on PreCompact", func(h *Hook) { h.Event = HookPreCompact }, "instruction"},
		{"empty text", func(h *Hook) { h.Text = "  " }, "text"},
		{"long text", func(h *Hook) { h.Text = strings.Repeat("a", MaxHookText+1) }, "text"},
		{"matcher on other event", func(h *Hook) { h.Matcher = "Bash" }, "matcher"},
		{"from on other event", func(h *Hook) { h.FromCol = "queued" }, "from"},
		{"to on other event", func(h *Hook) { h.ToCol = "done" }, "to"},
		{"column on other event", func(h *Hook) { h.Column = "done" }, "column"},
		{"column required", func(h *Hook) { h.Event = HookEnteredColumn }, "column"},
		{"unknown stage", func(h *Hook) { h.Event = HookBeforeMove; h.ToCol = "stage:99" }, "to"},
		{"unknown column key", func(h *Hook) { h.Event = HookBeforeMove; h.FromCol = "weird" }, "from"},
	}
	for _, c := range cases {
		h := ok
		c.mod(&h)
		err := CheckHook(h, stages)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error naming %q", c.name, err, c.want)
		}
	}
	// every problem is listed in one error
	err := CheckHook(Hook{Event: "x", Action: "y"}, nil)
	if err == nil || !strings.Contains(err.Error(), "name") || !strings.Contains(err.Error(), "event") || !strings.Contains(err.Error(), "text") {
		t.Errorf("combined: %v", err)
	}
}

func TestHooksCRUDAndOrder(t *testing.T) {
	s := newStore(t)
	p, _ := newProject(t, s)
	var ids []int64
	for _, n := range []string{"a", "b", "c"} {
		h := Hook{ProjectID: p.ID, Name: n, Event: HookStop, Action: HookActionCommand, Text: "echo " + n, Enabled: true}
		if err := s.CreateHook(&h); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, h.ID)
	}
	list, _ := s.ListHooks(p.ID)
	if len(list) != 3 || list[0].Name != "a" || list[2].Name != "c" || list[2].Position <= list[0].Position {
		t.Fatalf("list: %+v", list)
	}
	if err := s.ReorderHooks(p.ID, []int64{ids[2], ids[0], ids[1]}); err != nil {
		t.Fatal(err)
	}
	list, _ = s.ListHooks(p.ID)
	if list[0].Name != "c" || list[1].Name != "a" || list[2].Name != "b" {
		t.Fatalf("after reorder: %+v", list)
	}
	h, err := s.GetHook(ids[0])
	if err != nil || h.Name != "a" || !h.Enabled {
		t.Fatalf("get: %+v %v", h, err)
	}
	h.Name, h.Enabled, h.Text = "a2", false, "echo changed"
	if err := s.UpdateHook(&h); err != nil {
		t.Fatal(err)
	}
	h, _ = s.GetHook(ids[0])
	if h.Name != "a2" || h.Enabled || h.Text != "echo changed" {
		t.Fatalf("after update: %+v", h)
	}
	if err := s.DeleteHook(ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHook(ids[1]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted hook: %v", err)
	}
	for i := 2; i < MaxHooks; i++ {
		h := Hook{ProjectID: p.ID, Name: "x", Event: HookStop, Action: HookActionCommand, Text: "x"}
		if err := s.CreateHook(&h); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	over := Hook{ProjectID: p.ID, Name: "x", Event: HookStop, Action: HookActionCommand, Text: "x"}
	if err := s.CreateHook(&over); !errors.Is(err, ErrHooksFull) {
		t.Fatalf("51st: %v", err)
	}
}

func TestHookRunsFinishAndInterrupt(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := &Task{ProjectID: p.ID, Title: "t", AssigneeID: lead.ID}
	if err := s.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	mk := func() HookRun {
		r := HookRun{ProjectID: p.ID, TaskID: task.ID, HookID: 1, HookName: "h", Event: HookEnteredColumn, ToCol: "done", Status: "waiting"}
		if err := s.CreateHookRun(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	waiting, running, finished := mk(), mk(), mk()
	if err := s.SetHookRunRunning(running.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHookRunRunning(finished.ID); err != nil {
		t.Fatal(err)
	}
	exit := 3
	big := strings.Repeat("a", MaxHookOutput) + "TAIL"
	if err := s.FinishHookRun(finished.ID, "failed", &exit, big); err != nil {
		t.Fatal(err)
	}
	runs, err := s.ListHookRuns(task.ID)
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs: %v %v", runs, err)
	}
	if runs[0].ID != finished.ID || runs[2].ID != waiting.ID { // newest first
		t.Fatalf("order: %+v", runs)
	}
	f := runs[0]
	if f.Status != "failed" || f.ExitCode == nil || *f.ExitCode != 3 || f.EndedAt == nil ||
		len(f.Output) != MaxHookOutput || !strings.HasSuffix(f.Output, "TAIL") {
		t.Fatalf("finished: status=%s exit=%v len=%d", f.Status, f.ExitCode, len(f.Output))
	}
	flipped, err := s.InterruptHookRuns()
	if err != nil || len(flipped) != 2 {
		t.Fatalf("interrupted: %v %v", flipped, err)
	}
	runs, _ = s.ListHookRuns(task.ID)
	for _, r := range runs {
		switch r.ID {
		case waiting.ID, running.ID:
			if r.Status != "interrupted" {
				t.Errorf("run %d: %s", r.ID, r.Status)
			}
		case finished.ID:
			if r.Status != "failed" {
				t.Errorf("finished run changed: %s", r.Status)
			}
		}
	}
}

func TestBoardColumn(t *testing.T) {
	stages := []Stage{{ID: 5, Name: "QA"}}
	five, nine := int64(5), int64(9)
	cases := []struct {
		name string
		t    Task
		want string
	}{
		{"queued", Task{Status: StatusQueued}, "queued"},
		{"in progress", Task{Status: StatusInProgress}, "in_progress"},
		{"review", Task{Status: StatusReview}, "review"},
		{"blocked", Task{Status: StatusBlocked}, "review"},
		{"done", Task{Status: StatusDone}, "done"},
		{"stage task", Task{Status: StatusInProgress, StageID: &five}, "stage:5"},
		{"queued in stage", Task{Status: StatusQueued, StageID: &five}, "stage:5"},
		{"stage task in review", Task{Status: StatusReview, StageID: &five}, "review"},
		{"stage task done", Task{Status: StatusDone, StageID: &five}, "done"},
		{"unknown stage", Task{Status: StatusQueued, StageID: &nine}, "queued"},
		{"archived", Task{Status: StatusArchived}, ""},
	}
	for _, c := range cases {
		if got := BoardColumn(c.t, stages); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	for key, want := range map[string]string{"queued": "Queued", "in_progress": "In progress", "stage:5": "QA", "review": "Review", "done": "Done"} {
		if got := ColumnLabel(key, stages); got != want {
			t.Errorf("label %s: %q", key, got)
		}
	}
}

func TestTaskHookFailed(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := &Task{ProjectID: p.ID, Title: "t", AssigneeID: lead.ID}
	if err := s.CreateTask(task); err != nil {
		t.Fatal(err)
	}
	before, _ := s.GetTask(task.ID)
	if before.HookFailed != "" {
		t.Fatalf("default: %q", before.HookFailed)
	}
	if err := s.SetTaskHookFailed(task.ID, "lint"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetTask(task.ID)
	if got.HookFailed != "lint" || !got.UpdatedAt.Equal(before.UpdatedAt) {
		t.Fatalf("after set: %q updated %v vs %v", got.HookFailed, got.UpdatedAt, before.UpdatedAt)
	}
	if err := s.SetTaskHookFailed(task.ID, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetTask(task.ID)
	if got.HookFailed != "" {
		t.Fatalf("cleared: %q", got.HookFailed)
	}
}

func TestHookCreatedBy(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	user := Hook{ProjectID: p.ID, Name: "u", Event: HookStop, Action: HookActionCommand, Text: "ls", Enabled: true}
	agent := Hook{ProjectID: p.ID, Name: "a", Event: HookStop, Action: HookActionCommand, Text: "ls", Enabled: true, CreatedBy: &lead.ID}
	for _, h := range []*Hook{&user, &agent} {
		if err := s.CreateHook(h); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := s.GetHook(user.ID)
	if got.CreatedBy != nil {
		t.Fatalf("user rule: %+v", got.CreatedBy)
	}
	got, _ = s.GetHook(agent.ID)
	if got.CreatedBy == nil || *got.CreatedBy != lead.ID {
		t.Fatalf("agent rule: %+v", got.CreatedBy)
	}
	// an update does not change the author, even when the struct says otherwise
	got.Name, got.CreatedBy = "renamed", nil
	if err := s.UpdateHook(&got); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetHook(agent.ID)
	if got.Name != "renamed" || got.CreatedBy == nil || *got.CreatedBy != lead.ID {
		t.Fatalf("after update: %+v", got)
	}
}

func TestApplyHookRequestChecksProject(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	q := Project{Name: "Other", Workdir: t.TempDir()}
	if _, err := s.CreateProject(&q); err != nil {
		t.Fatal(err)
	}
	foreign := Hook{ProjectID: q.ID, Name: "f", Event: HookStop, Action: HookActionCommand, Text: "ls", Enabled: true}
	s.CreateHook(&foreign)
	req := HookRequest{ProjectID: p.ID, AgentID: lead.ID, Hook: foreign}
	if err := s.AddHookRequest(&req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyHookRequest(req.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a hook of another project: %v", err)
	}
	if r, _ := s.GetHookRequest(req.ID); r.Status != HookRequestOpen {
		t.Fatal("the request must stay open")
	}
}

// A new project starts with the default hooks, off and made by the user; both creation paths add them.
func TestDefaultHooksOnNewProject(t *testing.T) {
	for _, h := range DefaultHooks() {
		if err := CheckHook(h, nil); err != nil {
			t.Fatalf("default hook %q is invalid: %v", h.Name, err)
		}
	}
	s := newStore(t)
	s.DefaultHooks = true
	p, _ := newProject(t, s)
	q := Project{Name: "With team", Workdir: t.TempDir()}
	if _, err := s.CreateProjectWithTeam(&q, []NewMember{{Agent: Agent{Name: "Ana", Model: "sonnet"}, Parent: -1, Reviewer: -1}}); err != nil {
		t.Fatal(err)
	}
	for _, pid := range []int64{p.ID, q.ID} {
		list, err := s.ListHooks(pid)
		if err != nil || len(list) != len(DefaultHooks()) {
			t.Fatalf("project %d: %d hooks, %v", pid, len(list), err)
		}
		h := list[0]
		if h.Name != "Document new endpoints on Done" || h.Enabled || h.CreatedBy != nil || h.Column != "done" || h.Position != 1 {
			t.Errorf("project %d: %+v", pid, h)
		}
	}
}
