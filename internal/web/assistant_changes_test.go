package web

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hobstack/internal/appprefs"
	"hobstack/internal/assistant"
	"hobstack/internal/library"
	"hobstack/internal/store"
)

// changesEnv: a test server with an assistant whose changes go through the server's own routes, in the given mode.
func changesEnv(t *testing.T, mode *string) (*env, *assistant.Manager) {
	t.Helper()
	e := setup(t)
	e.srv.SetApp("", t.TempDir(), t.TempDir(), "", func() {})
	am := assistant.New(assistant.Deps{
		Starter: &asstStarter{}, DB: e.st, BaseURL: "http://127.0.0.1:1", Dir: filepath.Join(t.TempDir(), "assistant"),
		Prefs:   func() appprefs.Assistant { return appprefs.Assistant{Mode: *mode} },
		APIDo:   e.srv.InternalDo,
		Publish: func(ev assistant.Event) { e.srv.hub.PublishApp("assistant", ev) },
	})
	e.srv.SetAssistant(am)
	return e, am
}

// batchID: the "#N" in a change tool's answer
func batchID(t *testing.T, answer string) int64 {
	t.Helper()
	i := strings.Index(answer, "#")
	if i < 0 {
		t.Fatalf("no batch in %q", answer)
	}
	var id int64
	for _, c := range answer[i+1:] {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + int64(c-'0')
	}
	return id
}

func (e *env) batch(t *testing.T, id int64, action string) (int, assistant.BatchView, string) {
	t.Helper()
	code, raw := e.do(t, "POST", "/api/assistant/batches/"+strconv.FormatInt(id, 10)+"/"+action, map[string]any{})
	var v assistant.BatchView
	json.Unmarshal(raw, &v)
	return code, v, string(raw)
}

// Ask mode: a project change is Proposed (nothing changes), Apply saves it through PUT /api/projects/{id}, Undo puts
// it back, and an Undo after someone changed it again is refused.
func TestAssistantProposeApplyUndo(t *testing.T) {
	mode := appprefs.AssistantAsk
	e, am := changesEnv(t, &mode)
	p := e.createProject(t, t.TempDir())

	answer, err := am.Change("run1", "update_project", map[string]any{"project": p.Name, "goal": "Build the MCP server in Go",
		"context": "Stack: Go 1.25"})
	if err != nil || !strings.Contains(answer, "Proposed") {
		t.Fatalf("%q %v", answer, err)
	}
	id := batchID(t, answer)
	if got, _ := e.st.GetProject(p.ID); got.Goal != "Import" {
		t.Fatalf("changed before Apply: %q", got.Goal)
	}
	// the card is in the chat, with the lines computed from the state
	_, raw := e.do(t, "GET", "/api/assistant", nil)
	var g struct {
		Messages []store.AssistantMessage `json:"messages"`
		Batches  []assistant.BatchView    `json:"batches"`
	}
	json.Unmarshal(raw, &g)
	if len(g.Batches) != 1 || g.Batches[0].Status != "proposed" || len(g.Batches[0].Changes) != 2 ||
		g.Batches[0].Changes[0].Label != "Goal" || g.Batches[0].Changes[0].From != "Import" {
		t.Fatalf("batches: %+v", g.Batches)
	}
	if len(g.Messages) != 1 || g.Messages[0].Role != "batch" || g.Messages[0].BatchID != id {
		t.Fatalf("messages: %+v", g.Messages)
	}

	code, v, body := e.batch(t, id, "apply")
	if code != http.StatusOK || v.Status != "applied" {
		t.Fatalf("apply: %d %s", code, body)
	}
	got, _ := e.st.GetProject(p.ID)
	if got.Goal != "Build the MCP server in Go" || got.Context != "Stack: Go 1.25" || got.Name != p.Name || len(got.Folders) != 1 {
		t.Fatalf("after apply: %+v", got)
	}
	if code, _, _ := e.batch(t, id, "apply"); code != http.StatusConflict {
		t.Fatalf("second apply: %d", code)
	}

	code, v, body = e.batch(t, id, "undo")
	if code != http.StatusOK || v.Status != "undone" {
		t.Fatalf("undo: %d %s", code, body)
	}
	if got, _ := e.st.GetProject(p.ID); got.Goal != "Import" || got.Context != p.Context {
		t.Fatalf("after undo: %+v", got)
	}

	// changed again by the user after Apply: Undo is refused and nothing is written
	answer, _ = am.Change("run2", "update_project", map[string]any{"project": p.Name, "goal": "G2"})
	id = batchID(t, answer)
	e.batch(t, id, "apply")
	cur, _ := e.st.GetProject(p.ID)
	cur.Goal = "Mine"
	if err := e.st.UpdateProject(cur); err != nil {
		t.Fatal(err)
	}
	if code, _, body := e.batch(t, id, "undo"); code != http.StatusBadRequest || !strings.Contains(body, "changed again") {
		t.Fatalf("undo after a change: %d %s", code, body)
	}
	if got, _ := e.st.GetProject(p.ID); got.Goal != "Mine" {
		t.Fatalf("undo wrote: %q", got.Goal)
	}
}

// Mixed mode: a new task and Stop team happen at once; agent changes wait; Full autonomy and turning on a Library item
// always wait. add_agent / update_agent resolve names; Drop changes nothing.
func TestAssistantModes(t *testing.T) {
	mode := appprefs.AssistantMixed
	e, am := changesEnv(t, &mode)
	p := e.createProject(t, t.TempDir())
	root := e.root(t, p.ID)

	answer, err := am.Change("r", "create_task", map[string]any{"project": p.Name, "title": "Pick the MCP SDK", "assignee": root.Name})
	if err != nil || !strings.HasPrefix(answer, "Done") {
		t.Fatalf("task: %q %v", answer, err)
	}
	tasks, _ := e.st.ListTasks(p.ID)
	if len(tasks) != 1 || tasks[0].Title != "Pick the MCP SDK" || !tasks[0].ByUser {
		t.Fatalf("tasks: %+v", tasks)
	}
	// Undo of a queued task archives it
	if code, v, body := e.batch(t, batchID(t, answer), "undo"); code != 200 || v.Status != "undone" {
		t.Fatalf("undo task: %d %s", code, body)
	}
	if tasks, _ := e.st.ListTasks(p.ID); len(tasks) != 0 {
		t.Fatalf("task not archived: %+v", tasks)
	}

	answer, err = am.Change("r", "add_agent", map[string]any{"project": p.Name, "name": "Sentinel", "role": "Code Reviewer",
		"model": "opus", "lead": root.Name})
	if err != nil || !strings.Contains(answer, "Proposed") {
		t.Fatalf("add_agent: %q %v", answer, err)
	}
	add := batchID(t, answer)
	if code, v, body := e.batch(t, add, "apply"); code != 200 || v.Status != "applied" {
		t.Fatalf("apply add: %d %s", code, body)
	}
	agents, _ := e.st.ListAgents(p.ID)
	var sentinel store.Agent
	for _, a := range agents {
		if a.Name == "Sentinel" {
			sentinel = a
		}
	}
	if sentinel.ID == 0 || sentinel.Model != "opus" || sentinel.ParentID == nil || *sentinel.ParentID != root.ID {
		t.Fatalf("agents: %+v", agents)
	}

	answer, err = am.Change("r", "update_agent", map[string]any{"project": p.Name, "agent": root.Name, "reviewer": "sentinel", "effort": "high"})
	if err != nil {
		t.Fatal(err)
	}
	if code, _, body := e.batch(t, batchID(t, answer), "apply"); code != 200 {
		t.Fatalf("apply update: %d %s", code, body)
	}
	if a, _ := e.st.GetAgent(root.ID); a.ReviewerID == nil || *a.ReviewerID != sentinel.ID || a.Effort != "high" {
		t.Fatalf("root: %+v", a)
	}

	// unknown names and models are refused before any card
	if _, err := am.Change("r", "update_agent", map[string]any{"project": p.Name, "agent": "Ghost", "role": "x"}); err == nil {
		t.Fatal("unknown agent accepted")
	}
	if _, err := am.Change("r", "add_agent", map[string]any{"project": p.Name, "name": "X", "role": "y", "model": "gpt-5"}); err == nil {
		t.Fatal("unknown model accepted")
	}

	// Full autonomy waits even in Direct mode; Drop changes nothing
	mode = appprefs.AssistantDirect
	answer, _ = am.Change("r", "update_project", map[string]any{"project": p.Name, "full_autonomy": true})
	if !strings.Contains(answer, "Proposed") {
		t.Fatalf("autonomy: %q", answer)
	}
	if code, v, _ := e.batch(t, batchID(t, answer), "drop"); code != 200 || v.Status != "dropped" {
		t.Fatalf("drop: %d", code)
	}
	if got, _ := e.st.GetProject(p.ID); got.Autonomy {
		t.Fatal("autonomy turned on")
	}
	// Direct: Stop team at once, and a value already set is no card
	answer, _ = am.Change("r", "stop_team", map[string]any{"project": p.ID})
	if !strings.HasPrefix(answer, "Done") {
		t.Fatalf("stop: %q", answer)
	}
	if got, _ := e.st.GetProject(p.ID); !got.Paused {
		t.Fatal("not paused")
	}
	if answer, _ = am.Change("r", "stop_team", map[string]any{"project": p.ID}); !strings.HasPrefix(answer, "Nothing to change") {
		t.Fatalf("again: %q", answer)
	}
}

// Direct mode: stages, recurring tasks and folders go through their routes and Undo puts them back; a task Kai creates
// says so in its history.
func TestAssistantMoreChanges(t *testing.T) {
	mode := appprefs.AssistantDirect
	e, am := changesEnv(t, &mode)
	p := e.createProject(t, t.TempDir())
	root := e.root(t, p.ID)
	dev := e.addWorker(t, p.ID, "Pixel")

	// the task's history names the assistant
	answer, err := am.Change("r", "create_task", map[string]any{"project": p.Name, "title": "Check the SDK", "assignee": dev.Name})
	if err != nil {
		t.Fatal(err)
	}
	tasks, _ := e.st.ListTasks(p.ID)
	evs, _ := e.st.ListTaskEvents(tasks[0].ID)
	if len(evs) == 0 || evs[0].Text != "Created by you (via Kai)" {
		t.Fatalf("events: %+v", evs)
	}
	e.batch(t, batchID(t, answer), "undo")

	// stages: added in order with their agents, then Undo removes them
	answer, err = am.Change("r", "set_stages", map[string]any{"project": p.Name, "stages": []any{
		map[string]any{"name": "Build", "agents": []any{"pixel"}},
		map[string]any{"name": "QA", "kind": "check", "agents": []any{root.Name}},
	}})
	if err != nil || !strings.HasPrefix(answer, "Done") {
		t.Fatalf("stages: %q %v", answer, err)
	}
	st, _ := e.st.ListStages(p.ID)
	if len(st) != 2 || st[0].Name != "Build" || st[1].Kind != "check" || len(st[0].AgentIDs) != 1 || st[0].AgentIDs[0] != dev.ID {
		t.Fatalf("stages: %+v", st)
	}
	if _, err := am.Change("r", "set_stages", map[string]any{"project": p.Name, "stages": []any{map[string]any{"name": "X", "kind": "odd"}}}); err == nil {
		t.Fatal("bad kind accepted")
	}
	if code, _, body := e.batch(t, batchID(t, answer), "undo"); code != 200 {
		t.Fatalf("undo stages: %s", body)
	}
	if st, _ := e.st.ListStages(p.ID); len(st) != 0 {
		t.Fatalf("stages after undo: %+v", st)
	}

	// recurring: create, change, delete; each Undo puts it back
	answer, err = am.Change("r", "create_recurring", map[string]any{"project": p.Name, "title": "Nightly import", "assignee": dev.Name,
		"schedule": map[string]any{"kind": "weekly", "at": "07:30", "weekdays": []any{"mon", "fri"}}})
	if err != nil || !strings.HasPrefix(answer, "Done") {
		t.Fatalf("recurring: %q %v", answer, err)
	}
	recs, _ := e.st.ListRecurring(p.ID)
	if len(recs) != 1 || recs[0].Schedule.Weekdays != 1<<1|1<<5 || recs[0].Schedule.At != "07:30" || *recs[0].AssigneeID != dev.ID {
		t.Fatalf("recurring: %+v", recs)
	}
	ref := "R-" + strconv.FormatInt(recs[0].ID, 10)
	answer, _ = am.Change("r", "update_recurring", map[string]any{"project": p.Name, "recurring": ref, "enabled": false,
		"schedule": map[string]any{"kind": "daily", "at": "09:00"}})
	if r, _ := e.st.GetRecurring(recs[0].ID); r.Enabled || r.Schedule.Kind != "daily" {
		t.Fatalf("after update: %+v", r)
	}
	e.batch(t, batchID(t, answer), "undo")
	if r, _ := e.st.GetRecurring(recs[0].ID); !r.Enabled || r.Schedule.Kind != "weekly" {
		t.Fatalf("after undo: %+v", r)
	}
	answer, _ = am.Change("r", "delete_recurring", map[string]any{"project": p.Name, "recurring": "nightly import"})
	if recs, _ := e.st.ListRecurring(p.ID); len(recs) != 0 {
		t.Fatalf("not deleted: %+v", recs)
	}
	e.batch(t, batchID(t, answer), "undo")
	if recs, _ := e.st.ListRecurring(p.ID); len(recs) != 1 || recs[0].Title != "Nightly import" {
		t.Fatalf("not restored: %+v", recs)
	}

	// folders always wait for Apply, even in Direct mode
	extra := filepath.Join(t.TempDir(), "docs")
	answer, _ = am.Change("r", "add_folder", map[string]any{"project": p.Name, "path": extra, "name": "docs", "context": "The docs site"})
	if !strings.Contains(answer, "Proposed") {
		t.Fatalf("folder: %q", answer)
	}
	add := batchID(t, answer)
	if code, _, body := e.batch(t, add, "apply"); code != 200 {
		t.Fatalf("apply folder: %s", body)
	}
	got, _ := e.st.GetProject(p.ID)
	if len(got.Folders) != 2 || got.Folders[1].Name != "docs" || got.Folders[1].Context != "The docs site" {
		t.Fatalf("folders: %+v", got.Folders)
	}
	// an agent on that folder; removing it moves the agent, Undo brings both back
	a, _ := e.st.GetAgent(dev.ID)
	a.FolderID = &got.Folders[1].ID
	if err := e.st.UpdateAgent(a); err != nil {
		t.Fatal(err)
	}
	answer, _ = am.Change("r", "remove_folder", map[string]any{"project": p.Name, "folder": "docs"})
	rm := batchID(t, answer)
	if code, _, body := e.batch(t, rm, "apply"); code != 200 {
		t.Fatalf("apply remove: %s", body)
	}
	if got, _ := e.st.GetProject(p.ID); len(got.Folders) != 1 {
		t.Fatalf("not removed: %+v", got.Folders)
	}
	if code, _, body := e.batch(t, rm, "undo"); code != 200 {
		t.Fatalf("undo remove: %s", body)
	}
	got, _ = e.st.GetProject(p.ID)
	a, _ = e.st.GetAgent(dev.ID)
	if len(got.Folders) != 2 || a.FolderID == nil || *a.FolderID != got.Folders[1].ID {
		t.Fatalf("after undo: %+v agent folder %v", got.Folders, a.FolderID)
	}
	// Undo of the first Apply takes the folder out again (the same path, back under its id)
	if code, _, body := e.batch(t, add, "undo"); code != 200 {
		t.Fatalf("undo add: %d %s", code, body)
	}
	if got, _ := e.st.GetProject(p.ID); len(got.Folders) != 1 {
		t.Fatalf("after undo add: %+v", got.Folders)
	}

	// a new Library item always waits; a name already in the Library is refused
	answer, err = am.Change("r", "install_mcp", map[string]any{"project": p.Name, "name": "playwright", "kind": "local",
		"description": "A browser", "command": "npx", "args": []any{"-y", "@playwright/mcp@latest"}})
	if err != nil || !strings.Contains(answer, "Proposed") {
		t.Fatalf("install: %q %v", answer, err)
	}
	if _, err := am.Change("r", "install_skill", map[string]any{"project": p.Name, "repo": "not a repo", "skill": "x"}); err == nil {
		t.Fatal("bad repo accepted")
	}
}

// install_mcp with keys: the card lists the key names, Apply without a value is refused (the card stays Proposed),
// Apply with the value installs (the probe gets it, the project keeps it as a secret) and the batch never stores it.
func TestAssistantInstallMCPKeys(t *testing.T) {
	mode := appprefs.AssistantDirect
	e, am := changesEnv(t, &mode)
	e.srv.SetLibrary(library.New(t.TempDir(), e.st))
	p := e.createProject(t, t.TempDir())

	if _, err := am.Change("r", "install_mcp", map[string]any{"project": p.Name, "name": "x", "kind": "remote",
		"description": "X", "url": "https://example.com/mcp", "secrets": []any{"Authorization: Bearer x"}}); err == nil || !strings.Contains(err.Error(), "header name") {
		t.Fatalf("a remote server with a value in the header name: %v", err)
	}
	if _, err := am.Change("r", "install_mcp", map[string]any{"project": p.Name, "name": "x", "kind": "local",
		"description": "X", "command": "npx", "secrets": []any{"tok-123 value"}}); err == nil {
		t.Fatal("a value passed as a key name was accepted")
	}

	args := []any{}
	for _, a := range helperArgs() {
		args = append(args, a)
	}
	answer, err := am.Change("r", "install_mcp", map[string]any{"project": p.Name, "name": "vehicles", "kind": "local",
		"description": "Vehicles", "command": "env", "args": args, "secrets": []any{"VEH_TOKEN"}})
	if err != nil || !strings.Contains(answer, "Proposed") {
		t.Fatalf("install: %q %v", answer, err)
	}
	id := batchID(t, answer)
	b, _ := e.st.GetAssistantBatch(id)
	if v := am.View(b); !slices.Equal(v.Keys, []string{"VEH_TOKEN"}) {
		t.Fatalf("keys on the card: %+v", v.Keys)
	}

	if code, _, body := e.batch(t, id, "apply"); code != 400 || !strings.Contains(body, "VEH_TOKEN") {
		t.Fatalf("apply without the key: %d %s", code, body)
	}
	if b, _ := e.st.GetAssistantBatch(id); b.Status != store.BatchProposed {
		t.Fatalf("after a refused apply: %s", b.Status)
	}

	code, raw := e.do(t, "POST", "/api/assistant/batches/"+strconv.FormatInt(id, 10)+"/apply",
		map[string]any{"keys": map[string]string{"VEH_TOKEN": "tok-123"}})
	if code != 200 || strings.Contains(string(raw), "tok-123") {
		t.Fatalf("apply with the key: %d %s", code, raw)
	}
	it, err := e.st.FindLibraryItem(store.KindMCP, "vehicles")
	if err != nil || !slices.Contains(it.ToolNames, "token_ok") {
		t.Fatalf("the probe did not get the key: %+v %v (apply: %s)", it.ToolNames, err, raw)
	}
	if sec, _ := e.st.Secrets(p.ID, it.ID); sec["VEH_TOKEN"] != "tok-123" {
		t.Fatalf("the key was not saved for the project: %v", sec)
	}
	b, _ = e.st.GetAssistantBatch(id)
	if b.Status != store.BatchApplied || strings.Contains(b.Ops, "tok-123") || strings.Contains(b.Changes, "tok-123") {
		t.Fatalf("the batch: %s %s %s", b.Status, b.Ops, b.Changes)
	}
}
