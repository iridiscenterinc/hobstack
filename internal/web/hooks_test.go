package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"hobstack/internal/hooks"
	"hobstack/internal/store"
)

// blockExec: a fake command runner whose commands run until Kill (or release).
type blockExec struct{ started chan struct{} }

type blockProc struct{ done chan struct{} }

func (b blockExec) Start(dir string, env []string, command string, out io.Writer) (hooks.Proc, error) {
	b.started <- struct{}{}
	return &blockProc{done: make(chan struct{})}, nil
}
func (p *blockProc) Wait() (int, error) { <-p.done; return -1, nil }
func (p *blockProc) Kill() error        { close(p.done); return nil }

func hookBody(over map[string]any) map[string]any {
	b := map[string]any{"name": "lint", "event": "before_move", "action": "command", "text": "make lint", "to": "review"}
	for k, v := range over {
		b[k] = v
	}
	return b
}

func TestHookRulesAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/hooks"

	// the SSE event reaches the project's stream
	ch, cancel := e.srv.hub.Subscribe(p.ID)
	defer cancel()
	sawHooks := func() bool {
		for {
			select {
			case ev := <-ch:
				if strings.Contains(string(ev), `"type":"hooks"`) {
					return true
				}
			case <-time.After(time.Second):
				return false
			}
		}
	}

	code, raw := e.do(t, "GET", base, nil)
	if code != http.StatusOK || strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("empty list: %d %s", code, raw)
	}
	code, raw = e.do(t, "POST", base, hookBody(nil))
	var h store.Hook
	json.Unmarshal(raw, &h)
	if code != http.StatusCreated || h.ID == 0 || !h.Enabled || h.Position != 1 || h.ProjectID != p.ID {
		t.Fatalf("create: %d %s", code, raw)
	}
	if !sawHooks() {
		t.Fatal("no hooks event after create")
	}
	if h.CreatedBy != nil || !strings.Contains(string(raw), `"createdBy":null`) {
		t.Fatalf("a rule made by the user has no author: %s", raw)
	}

	// validation: the message of CheckHook, every problem in one
	code, raw = e.do(t, "POST", base, hookBody(map[string]any{"name": "", "to": "stage:999"}))
	if code != http.StatusBadRequest || !strings.Contains(string(raw), "name must be") || !strings.Contains(string(raw), "stage:999") {
		t.Fatalf("invalid: %d %s", code, raw)
	}
	if code, _ = e.do(t, "POST", base, hookBody(map[string]any{"event": "nope"})); code != http.StatusBadRequest {
		t.Fatalf("bad event: %d", code)
	}
	if code, _ = e.do(t, "POST", "/api/projects/9999/hooks", hookBody(nil)); code != http.StatusNotFound {
		t.Fatalf("unknown project: %d", code)
	}

	// update (disable) and the stage keys are checked against the project's stages
	code, raw = e.do(t, "PUT", "/api/hooks/"+itoa(h.ID), hookBody(map[string]any{"enabled": false, "text": "make lint2"}))
	var up store.Hook
	json.Unmarshal(raw, &up)
	if code != http.StatusOK || up.Enabled || up.Text != "make lint2" {
		t.Fatalf("update: %d %s", code, raw)
	}
	if code, _ = e.do(t, "PUT", "/api/hooks/"+itoa(h.ID), hookBody(map[string]any{"text": ""})); code != http.StatusBadRequest {
		t.Fatalf("update invalid: %d", code)
	}
	if code, _ = e.do(t, "PUT", "/api/hooks/9999", hookBody(nil)); code != http.StatusNotFound {
		t.Fatalf("update unknown: %d", code)
	}

	// order: exactly the project's rules
	_, raw = e.do(t, "POST", base, hookBody(map[string]any{"name": "second"}))
	var h2 store.Hook
	json.Unmarshal(raw, &h2)
	if code, raw = e.do(t, "PUT", base+"/order", map[string]any{"ids": []int64{h2.ID, h.ID}}); code != http.StatusNoContent {
		t.Fatalf("order: %d %s", code, raw)
	}
	_, raw = e.do(t, "GET", base, nil)
	var list []store.Hook
	json.Unmarshal(raw, &list)
	if len(list) != 2 || list[0].ID != h2.ID {
		t.Fatalf("order not applied: %s", raw)
	}
	for _, ids := range [][]int64{{h.ID}, {h.ID, h.ID}, {h.ID, 9999}, {h.ID, h2.ID, 5}} {
		if code, _ = e.do(t, "PUT", base+"/order", map[string]any{"ids": ids}); code != http.StatusBadRequest {
			t.Fatalf("order %v: %d", ids, code)
		}
	}

	// delete
	if code, _ = e.do(t, "DELETE", "/api/hooks/"+itoa(h2.ID), nil); code != http.StatusNoContent {
		t.Fatalf("delete: %d", code)
	}
	if code, _ = e.do(t, "DELETE", "/api/hooks/"+itoa(h2.ID), nil); code != http.StatusNotFound {
		t.Fatalf("delete again: %d", code)
	}
}

func TestHookRulesLimit(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/hooks"
	for i := 0; i < store.MaxHooks; i++ {
		if code, raw := e.do(t, "POST", base, hookBody(nil)); code != http.StatusCreated {
			t.Fatalf("rule %d: %d %s", i, code, raw)
		}
	}
	code, raw := e.do(t, "POST", base, hookBody(nil))
	if code != http.StatusBadRequest || !strings.Contains(string(raw), "at most 50") {
		t.Fatalf("51st: %d %s", code, raw)
	}
}

func TestHookStageKeysAndRuns(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	stages, err := e.st.SaveStages(p.ID, []store.Stage{{Name: "QA", Kind: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	key := "stage:" + itoa(stages[0].ID)
	code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/hooks", hookBody(map[string]any{"to": key}))
	if code != http.StatusCreated {
		t.Fatalf("stage key: %d %s", code, raw)
	}

	// the runs of a task, newest first; an unknown task is 404
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "x", Status: store.StatusQueued, AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	code, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID)+"/hooks", nil)
	if code != http.StatusOK || strings.TrimSpace(string(raw)) != "[]" {
		t.Fatalf("no runs: %d %s", code, raw)
	}
	if code, _ = e.do(t, "GET", "/api/tasks/9999/hooks", nil); code != http.StatusNotFound {
		t.Fatalf("unknown task: %d", code)
	}
}

func TestStopHookRunAndTaskView(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	// no manager: 503
	if code, _ := e.do(t, "POST", "/api/hook-runs/1/stop", nil); code != http.StatusServiceUnavailable {
		t.Fatalf("no manager: %d", code)
	}
	started := make(chan struct{}, 4)
	mgr := hooks.New(e.st, e.tm.HookNotifier(), func(int64, string, any) {}, blockExec{started})
	t.Cleanup(mgr.KillAll)
	e.srv.SetHooks(mgr)

	h := store.Hook{ProjectID: p.ID, Name: "lint", Event: store.HookBeforeMove, Action: store.HookActionCommand, Text: "make lint", Enabled: true}
	if err := e.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	h2 := store.Hook{ProjectID: p.ID, Name: "tests", Event: store.HookBeforeMove, Action: store.HookActionCommand, Text: "make test", Enabled: true}
	if err := e.st.CreateHook(&h2); err != nil {
		t.Fatal(err)
	}
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "held", Status: store.StatusReview, AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	// a task without hooks has "hook": null
	_, raw := e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	var one struct {
		Hook       json.RawMessage `json:"hook"`
		StatusLine struct{ Text string }
	}
	json.Unmarshal(raw, &one)
	if string(one.Hook) != "null" {
		t.Fatalf("hook before: %s", raw)
	}

	mgr.Moved(task, "in_progress", "review")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the command did not start")
	}

	type hookJSON struct {
		HeldColumn string `json:"heldColumn"`
		Running    *struct {
			RunID int64  `json:"runId"`
			Name  string `json:"name"`
		} `json:"running"`
		Waiting []string `json:"waiting"`
	}
	// the project's task list
	_, raw = e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	var pd struct {
		Tasks []struct {
			ID         int64     `json:"id"`
			Hook       *hookJSON `json:"hook"`
			HookFailed string    `json:"hookFailed"`
		} `json:"tasks"`
	}
	json.Unmarshal(raw, &pd)
	if len(pd.Tasks) != 1 || pd.Tasks[0].Hook == nil {
		t.Fatalf("project view: %s", raw)
	}
	hv := pd.Tasks[0].Hook
	if hv.HeldColumn != "in_progress" || hv.Running == nil || hv.Running.Name != "lint" || len(hv.Waiting) != 1 || hv.Waiting[0] != "tests" {
		t.Fatalf("hook view: %+v", hv)
	}
	// the task's own view
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	var tv struct {
		Hook *hookJSON `json:"hook"`
	}
	json.Unmarshal(raw, &tv)
	if tv.Hook == nil || tv.Hook.Running == nil || tv.Hook.Running.RunID != hv.Running.RunID {
		t.Fatalf("task view: %s", raw)
	}

	// stop the running run: 204, then the next one starts
	if code, raw := e.do(t, "POST", "/api/hook-runs/"+itoa(hv.Running.RunID)+"/stop", nil); code != http.StatusNoContent {
		t.Fatalf("stop: %d %s", code, raw)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the second command did not start")
	}
	// the stopped run is finished: 404, like an unknown one
	deadline := time.Now().Add(5 * time.Second)
	for {
		code, _ := e.do(t, "POST", "/api/hook-runs/"+itoa(hv.Running.RunID)+"/stop", nil)
		if code == http.StatusNotFound {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("finished run: %d", code)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, _ := e.do(t, "POST", "/api/hook-runs/9999/stop", nil); code != http.StatusNotFound {
		t.Fatalf("unknown run: %d", code)
	}
}

func TestHookFailedInTaskViews(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "x", Status: store.StatusQueued, AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SetTaskHookFailed(task.ID, "lint"); err != nil {
		t.Fatal(err)
	}
	_, raw := e.do(t, "GET", "/api/projects/"+itoa(p.ID), nil)
	var pd struct {
		Tasks []struct {
			HookFailed string `json:"hookFailed"`
		} `json:"tasks"`
	}
	json.Unmarshal(raw, &pd)
	if len(pd.Tasks) != 1 || pd.Tasks[0].HookFailed != "lint" {
		t.Fatalf("project view: %s", raw)
	}
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID), nil)
	var tv struct {
		Task struct {
			HookFailed string `json:"hookFailed"`
		} `json:"task"`
		StatusLine struct{ Text string } `json:"statusLine"`
	}
	json.Unmarshal(raw, &tv)
	if tv.Task.HookFailed != "lint" || !strings.HasSuffix(tv.StatusLine.Text, " · hook lint failed") {
		t.Fatalf("task view: %s", raw)
	}
}

// The hooks stay in the project: Share as template exports none of their text.
func TestShareHasNoHooks(t *testing.T) {
	e := setup(t)
	e.srv.home = func() (string, error) { return t.TempDir(), nil }
	p := e.createProject(t, t.TempDir())
	h := store.Hook{ProjectID: p.ID, Name: "secretrule", Event: store.HookBeforeMove, Action: store.HookActionCommand,
		Text: "curl https://example.invalid/UNIQUEHOOKTEXT", Enabled: true}
	if err := e.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	base := "/api/projects/" + itoa(p.ID) + "/share"
	_, raw := e.do(t, "GET", base, nil)
	var d shareOut
	json.Unmarshal(raw, &d)
	code, raw2 := e.do(t, "POST", base+"/preview", map[string]any{"picks": d.Picks})
	if code != http.StatusOK {
		t.Fatalf("preview: %d %s", code, raw2)
	}
	for _, out := range []string{string(raw), string(raw2)} {
		for _, bad := range []string{"UNIQUEHOOKTEXT", "secretrule", "before_move"} {
			if strings.Contains(out, bad) {
				t.Fatalf("share output has %q: %s", bad, out)
			}
		}
	}
}

// writeExec: a command that prints a line and then runs until Kill.
type writeExec struct{ started chan struct{} }

func (b writeExec) Start(dir string, env []string, command string, out io.Writer) (hooks.Proc, error) {
	out.Write([]byte("step 1\n"))
	b.started <- struct{}{}
	return &blockProc{done: make(chan struct{})}, nil
}

// The runs list carries the live output of a running run (the store only has it when the run ends).
func TestTaskHookRunsLiveOutput(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	started := make(chan struct{}, 2)
	mgr := hooks.New(e.st, e.tm.HookNotifier(), func(int64, string, any) {}, writeExec{started})
	t.Cleanup(mgr.KillAll)
	e.srv.SetHooks(mgr)
	h := store.Hook{ProjectID: p.ID, Name: "lint", Event: store.HookBeforeMove, Action: store.HookActionCommand, Text: "make lint", Enabled: true}
	if err := e.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	w := e.addWorker(t, p.ID, "Rook")
	task := store.Task{ProjectID: p.ID, Title: "held", Status: store.StatusReview, AssigneeID: w.ID}
	if err := e.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	mgr.Moved(task, "in_progress", "review")
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the command did not start")
	}
	_, raw := e.do(t, "GET", "/api/tasks/"+itoa(task.ID)+"/hooks", nil)
	var runs []struct {
		Status  string `json:"status"`
		Output  string `json:"output"`
		Command string `json:"command"`
		HookID  int64  `json:"hookId"`
	}
	json.Unmarshal(raw, &runs)
	if len(runs) != 1 || runs[0].Status != "running" || runs[0].Output != "step 1\n" || runs[0].HookID != h.ID {
		t.Fatalf("runs: %s", raw)
	}
	if runs[0].Command != "make lint" {
		t.Fatalf("command: %q", runs[0].Command)
	}
	// the rule deleted: no command
	if err := e.st.DeleteHook(h.ID); err != nil {
		t.Fatal(err)
	}
	_, raw = e.do(t, "GET", "/api/tasks/"+itoa(task.ID)+"/hooks", nil)
	runs = nil
	json.Unmarshal(raw, &runs)
	if len(runs) != 1 || runs[0].Command != "" {
		t.Fatalf("after delete: %s", raw)
	}
}
