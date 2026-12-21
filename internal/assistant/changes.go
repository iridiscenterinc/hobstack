package assistant

// changes.go: phase 2, the assistant changes things (spec: "Batches, Apply, Undo"). Each change tool call becomes one
// batch: the tool validates its arguments against the current state, the server writes the card's lines from that
// state (never the model), and the mode decides whether it is applied at once or Proposed for the user's Apply / Drop.
// Apply and Undo go through the app's own HTTP routes (Deps.APIDo), so every check and side effect of the pages holds
// (validation, the board's live events, Kick). Undo puts back the values from before only while nobody changed them
// since; an applied batch keeps those values in its ops.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"hobstack/internal/appprefs"
	"hobstack/internal/models"
	"hobstack/internal/store"
)

// changeTools: the assistant's tools that change something (each call = one batch).
var changeTools = []string{"update_project", "add_agent", "update_agent", "remove_agent", "set_library_item",
	"create_task", "start_team", "stop_team", "set_stages", "create_recurring", "update_recurring", "delete_recurring",
	"add_folder", "update_folder", "remove_folder", "install_mcp", "install_skill"}

// op kinds
const (
	opProject  = "project"   // fields of the project (PUT /api/projects/{id})
	opAgent    = "agent"     // fields of an agent (PUT /api/agents/{id}); remove_agent = detach
	opAddAgent = "add_agent" // POST /api/projects/{id}/agents
	opLibrary  = "library"   // a Library item on / off in the project (PUT /api/projects/{id}/library/{item})
	opTask     = "task"      // a new task (POST /api/projects/{id}/tasks)
	opTeam     = "team"      // start / stop the team
)

// op is one operation of a batch, saved as JSON in assistant_batches.ops.
type op struct {
	Kind      string         `json:"kind"`
	ProjectID int64          `json:"projectId"`
	AgentID   int64          `json:"agentId,omitempty"`
	ItemID    int64          `json:"itemId,omitempty"`
	Set       map[string]any `json:"set,omitempty"`  // project / agent: API field -> new value
	Body      map[string]any `json:"body,omitempty"` // add_agent / task: the POST body
	On        *bool          `json:"on,omitempty"`   // library: installed; team: running
	// once applied
	Before    map[string]any `json:"before,omitempty"` // the values the fields had
	After     map[string]any `json:"after,omitempty"`  // the values saved (Undo checks nobody changed them since)
	CreatedID int64          `json:"createdId,omitempty"`
}

// Change is one line of a card: "Goal: <from> → <to>". From is "" for something new.
type Change struct {
	Label string `json:"label"`
	From  string `json:"from,omitempty"`
	To    string `json:"to"`
}

// BatchView is a batch as the chat draws it (GET /api/assistant, the "batch" event, Apply / Drop / Undo answers).
type BatchView struct {
	store.AssistantBatch
	ProjectName string   `json:"projectName,omitempty"`
	Changes     []Change `json:"changes"`
	Keys        []string `json:"keys,omitempty"` // a Proposed install_mcp: the keys the card asks for at Apply
}

// keysOf: the names of the keys the batch's installs need (the values come with Apply).
func keysOf(ops []op) []string {
	var out []string
	for _, o := range ops {
		if o.Kind != opInstallMCP {
			continue
		}
		list, _ := o.Body["secrets"].([]any)
		for _, k := range list {
			if s, ok := k.(string); ok && s != "" && !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// ErrBatchState: Apply / Drop on a batch that is no longer Proposed, Undo on one that is not applied.
var ErrBatchState = errors.New("this change was already decided")

// a tool call's result before it is saved
type planned struct {
	title   string
	project int64
	ops     []op
	changes []Change
	always  string // != "": always Proposed, whatever the mode (why, shown on the card)
	direct  bool   // Mixed mode applies it directly (tasks, start / stop team)
}

// mustAsk: the batch waits for the user's Apply. Until a mode is chosen everything is Proposed; Ask = everything;
// Mixed = everything but tasks and start / stop team; Direct = nothing but what always asks.
func mustAsk(mode string, p planned) bool {
	if p.always != "" {
		return true
	}
	switch mode {
	case appprefs.AssistantDirect:
		return false
	case appprefs.AssistantMixed:
		return !p.direct
	}
	return true
}

// Change runs a change tool for the run runID: validates, saves the batch with its card, then applies it when the
// mode allows. The answer tells the model what happened (or that the user decides).
func (m *Manager) Change(runID, tool string, args map[string]any) (string, error) {
	p, err := m.plan(tool, args)
	if err != nil {
		return "", err
	}
	if len(p.changes) == 0 {
		return "Nothing to change: the values are already the ones asked.", nil
	}
	ops, _ := json.Marshal(p.ops)
	changes, _ := json.Marshal(p.changes)
	b := store.AssistantBatch{Status: store.BatchProposed, Tool: tool, ProjectID: p.project, Title: p.title,
		Ops: string(ops), Changes: string(changes), Note: p.always}
	if err := m.d.DB.AddAssistantBatch(&b); err != nil {
		return "", err
	}
	msg := store.AssistantMessage{Role: "batch", Text: p.title, RunID: runID, BatchID: b.ID}
	if err := m.d.DB.AddAssistantMessage(&msg); err != nil {
		return "", err
	}
	m.publish("message", msg)
	m.publishBatch(b.ID)
	if mustAsk(m.prefs().Mode, p) {
		why := ""
		if p.always != "" {
			why = " (" + p.always + ")"
		}
		return fmt.Sprintf("Proposed to the user as #%d: %s%s. Nothing changed yet: it waits for their Apply on the card "+
			"in the chat. Do not ask them to do it by hand; you will be told in your next turn.", b.ID, p.title, why), nil
	}
	v, err := m.applyBatch(b.ID, false, nil)
	if err != nil {
		return "", err
	}
	if v.Status == store.BatchFailed {
		return "", fmt.Errorf("could not apply #%d (%s): %s", b.ID, p.title, v.Error)
	}
	return fmt.Sprintf("Done #%d: %s. The user can Undo it from the card in the chat.", b.ID, p.title), nil
}

// ---- planning: arguments -> ops + card lines ----

func (m *Manager) plan(tool string, args map[string]any) (planned, error) {
	p, err := m.findProject(args["project"])
	if err != nil {
		return planned{}, err
	}
	switch tool {
	case "update_project":
		return m.planProject(p, args)
	case "add_agent":
		return m.planAddAgent(p, args)
	case "update_agent":
		return m.planAgent(p, args, false)
	case "remove_agent":
		return m.planAgent(p, args, true)
	case "set_library_item":
		return m.planLibrary(p, args)
	case "create_task":
		return m.planTask(p, args)
	case "set_stages":
		return m.planStages(p.ID, p.Name, args)
	case "create_recurring", "update_recurring", "delete_recurring":
		return m.planRecurring(p.ID, p.Name, tool, args)
	case "add_folder", "update_folder", "remove_folder":
		return m.planFolder(p.ID, p.Name, tool, args)
	case "install_mcp", "install_skill":
		return m.planInstall(p.ID, p.Name, tool, args)
	case "start_team", "stop_team":
		run := tool == "start_team"
		if run == !p.Paused {
			return planned{project: p.ID}, nil // already so
		}
		state := map[bool]string{true: "running", false: "stopped"}
		verb := map[bool]string{true: "Start", false: "Stop"}
		return planned{title: verb[run] + " the team of " + p.Name, project: p.ID, direct: true,
			ops:     []op{{Kind: opTeam, ProjectID: p.ID, On: &run}},
			changes: []Change{{Label: "Team", From: state[!run], To: state[run]}}}, nil
	}
	return planned{}, fmt.Errorf("unknown tool %q", tool)
}

// project fields: the tool's argument -> the API field and the card's label
var projectFields = []struct{ arg, api, label string }{
	{"name", "name", "Name"},
	{"goal", "goal", "Goal"},
	{"context", "context", "Shared context"},
	{"category", "category", "Category"},
	{"max_parallel", "maxParallel", "Agents working at once"},
	{"full_autonomy", "autonomy", "Full autonomy"},
}

// projectBody: the fields PUT /api/projects/{id} replaces (the folders are left out: the route keeps them).
func projectBody(p store.Project) map[string]any {
	return normalizeMap(map[string]any{"name": p.Name, "goal": p.Goal, "context": p.Context, "category": p.Category,
		"maxParallel": p.MaxParallel, "budgetUsd": p.BudgetUSD, "autonomy": p.Autonomy})
}

func (m *Manager) planProject(p store.Project, args map[string]any) (planned, error) {
	cur := projectBody(p)
	set := map[string]any{}
	var changes []Change
	always := ""
	for _, f := range projectFields {
		v, ok := args[f.arg]
		if !ok || v == nil {
			continue
		}
		switch f.api {
		case "maxParallel":
			n, ok := v.(float64)
			if !ok || n < 1 || n != float64(int(n)) {
				return planned{}, errors.New("max_parallel must be a whole number, 1 or more")
			}
		case "autonomy":
			on, ok := v.(bool)
			if !ok {
				return planned{}, errors.New("full_autonomy must be true or false")
			}
			if on {
				always = "Always asks you: Full autonomy changes how the agents act without you"
			}
		default:
			s, ok := v.(string)
			if !ok {
				return planned{}, fmt.Errorf("%s must be text", f.arg)
			}
			v = strings.TrimSpace(s)
			if f.api == "name" && v == "" {
				return planned{}, errors.New("the project's name cannot be empty")
			}
		}
		v = normalize(v)
		if equal(cur[f.api], v) {
			continue
		}
		set[f.api] = v
		changes = append(changes, Change{Label: f.label, From: show(cur[f.api]), To: show(v)})
	}
	if len(set) == 0 && !hasAny(args, "name", "goal", "context", "category", "max_parallel", "full_autonomy") {
		return planned{}, errors.New("give at least one field to change: name, goal, context, category, max_parallel, full_autonomy")
	}
	return planned{title: "Update " + p.Name, project: p.ID, always: always,
		ops: []op{{Kind: opProject, ProjectID: p.ID, Set: set}}, changes: changes}, nil
}

// agent fields: the tool's argument -> the API field and the card's label (lead / reviewer are names, resolved)
var agentFields = []struct{ arg, api, label string }{
	{"name", "name", "Name"},
	{"role", "role", "Role"},
	{"model", "model", "Model"},
	{"effort", "effort", "Effort"},
	{"lead", "parentId", "Reports to"},
	{"reviewer", "reviewerId", "Reviewed by"},
	{"responsibilities", "responsibilities", "Responsibilities"},
	{"instructions", "instructions", "Extra instructions"},
	{"background", "background", "Background"},
	{"done_def", "doneDef", "Definition of done"},
}

// agentBody: the fields PUT /api/agents/{id} replaces.
func agentBody(a store.Agent) map[string]any {
	return normalizeMap(map[string]any{"name": a.Name, "role": a.Role, "model": a.Model, "effort": a.Effort,
		"background": a.Background, "instructions": a.Instructions, "doneDef": a.DoneDef, "tools": a.Tools,
		"responsibilities": a.Responsibilities, "parentId": a.ParentID, "reviewerId": a.ReviewerID,
		"detached": a.Detached, "folderId": a.FolderID})
}

// noOne: what the model writes for "no lead" (a root, reports to the user) or "no reviewer"
func noOne(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "-", "none", "nobody", "user", "the user", "you":
		return true
	}
	return false
}

// agentValues turns the tool's fields into API values (names -> ids, checks); self = the agent being changed (0 = new).
func (m *Manager) agentValues(agents []store.Agent, args map[string]any, self int64) (map[string]any, error) {
	out := map[string]any{}
	var problems []string
	for _, f := range agentFields {
		v, ok := args[f.arg]
		if !ok || v == nil {
			continue
		}
		s, isStr := v.(string)
		if !isStr {
			problems = append(problems, f.arg+" must be text")
			continue
		}
		s = strings.TrimSpace(s)
		switch f.api {
		case "parentId", "reviewerId":
			if s == "" {
				continue
			}
			if noOne(s) {
				out[f.api] = nil
				continue
			}
			a, ok := agentNamed(agents, s)
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: no agent named %q in the project", f.arg, s))
				continue
			}
			if a.ID == self {
				problems = append(problems, f.arg+" cannot be the agent itself")
				continue
			}
			out[f.api] = float64(a.ID)
		case "model":
			if !models.Valid(s) {
				problems = append(problems, fmt.Sprintf("unknown model %q; use one of: %s", s, modelIDs()))
				continue
			}
			out[f.api] = s
		case "effort":
			if !models.ValidEffort(s) {
				problems = append(problems, fmt.Sprintf("unknown effort %q; use \"\" (default) or one of: %s", s, strings.Join(models.Efforts, ", ")))
				continue
			}
			out[f.api] = s
		case "name":
			if s == "" {
				problems = append(problems, "the name cannot be empty")
				continue
			}
			if a, ok := agentNamed(agents, s); ok && a.ID != self {
				problems = append(problems, fmt.Sprintf("an agent named %s already exists in the project", a.Name))
				continue
			}
			out[f.api] = s
		default:
			out[f.api] = s
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return out, nil
}

func modelIDs() string {
	ids := make([]string, len(models.All))
	for i, m := range models.All {
		ids[i] = m.ID
	}
	return strings.Join(ids, ", ")
}

func agentNamed(agents []store.Agent, name string) (store.Agent, bool) {
	for _, a := range agents {
		if strings.EqualFold(a.Name, strings.TrimSpace(name)) {
			return a, true
		}
	}
	return store.Agent{}, false
}

// showAgentField: a value of an agent field as the card shows it (ids -> names)
func showAgentField(agents []store.Agent, api string, v any) string {
	switch api {
	case "parentId":
		if v == nil {
			return "you (it is a root)"
		}
	case "reviewerId":
		if v == nil {
			return "nobody"
		}
	default:
		return show(v)
	}
	id := int64(toFloat(v))
	for _, a := range agents {
		if a.ID == id {
			return a.Name
		}
	}
	return fmt.Sprintf("agent #%d", id)
}

func (m *Manager) planAgent(p store.Project, args map[string]any, remove bool) (planned, error) {
	agents, err := m.d.DB.ListAgents(p.ID)
	if err != nil {
		return planned{}, err
	}
	a, ok := agentNamed(agents, argString(args, "agent"))
	if !ok {
		return planned{}, fmt.Errorf("no agent named %q in %s; agents: %s", argString(args, "agent"), p.Name, agentNames(agents))
	}
	cur := agentBody(a)
	var want map[string]any
	if remove {
		// detach, like the canvas: it keeps its tasks and history and can be linked back
		want = map[string]any{"parentId": nil, "detached": true}
	} else if want, err = m.agentValues(agents, args, a.ID); err != nil {
		return planned{}, err
	}
	set := map[string]any{}
	var changes []Change
	for _, f := range agentFields {
		v, ok := want[f.api]
		if !ok {
			continue
		}
		v = normalize(v)
		if equal(cur[f.api], v) {
			continue
		}
		set[f.api] = v
		changes = append(changes, Change{Label: a.Name + " · " + f.label, From: showAgentField(agents, f.api, cur[f.api]),
			To: showAgentField(agents, f.api, v)})
	}
	if remove {
		if a.Detached {
			return planned{project: p.ID}, nil
		}
		set = want
		changes = []Change{{Label: a.Name, From: "in the team", To: "detached (keeps its tasks and history; link it back on the canvas)"}}
	} else if a.Detached && hasKey(want, "parentId") {
		set["detached"] = false // giving it a lead (or making it a root) links it back
		changes = append(changes, Change{Label: a.Name, From: "detached", To: "in the team"})
	}
	if len(want) == 0 {
		return planned{}, errors.New("give at least one field to change: name, role, model, effort, lead, reviewer, responsibilities, instructions, background, done_def")
	}
	title := "Update " + a.Name
	if remove {
		title = "Detach " + a.Name + " from the team"
	}
	return planned{title: title + " (" + p.Name + ")", project: p.ID,
		ops: []op{{Kind: opAgent, ProjectID: p.ID, AgentID: a.ID, Set: set}}, changes: changes}, nil
}

func agentNames(agents []store.Agent) string {
	names := make([]string, len(agents))
	for i, a := range agents {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

func (m *Manager) planAddAgent(p store.Project, args map[string]any) (planned, error) {
	agents, err := m.d.DB.ListAgents(p.ID)
	if err != nil {
		return planned{}, err
	}
	if argString(args, "name") == "" || argString(args, "role") == "" {
		return planned{}, errors.New("name and role are required")
	}
	vals, err := m.agentValues(agents, args, 0)
	if err != nil {
		return planned{}, err
	}
	if _, ok := vals["model"]; !ok {
		vals["model"] = DefaultModel
	}
	body := map[string]any{"tools": []any{}}
	for k, v := range vals {
		body[k] = v
	}
	body = normalizeMap(body)
	var changes []Change
	for _, f := range agentFields {
		if v, ok := body[f.api]; ok && f.api != "name" {
			if s, isStr := v.(string); isStr && s == "" {
				continue
			}
			changes = append(changes, Change{Label: f.label, To: showAgentField(agents, f.api, v)})
		}
	}
	if _, ok := body["parentId"]; !ok {
		changes = append(changes, Change{Label: "Reports to", To: "you (it is a root)"})
	}
	return planned{title: "Add agent " + vals["name"].(string) + " to " + p.Name, project: p.ID,
		ops: []op{{Kind: opAddAgent, ProjectID: p.ID, Body: body}}, changes: changes}, nil
}

func (m *Manager) planLibrary(p store.Project, args map[string]any) (planned, error) {
	on, ok := args["on"].(bool)
	if !ok {
		return planned{}, errors.New("on must be true or false")
	}
	name := argString(args, "item")
	items, err := m.d.DB.ListLibraryItems("")
	if err != nil {
		return planned{}, err
	}
	var it *store.LibraryItem
	for i := range items {
		if strings.EqualFold(items[i].Name, name) {
			it = &items[i]
		}
	}
	if it == nil {
		return planned{}, fmt.Errorf("no Library item named %q", name)
	}
	installs, err := m.d.DB.EffectiveInstalls(p.ID)
	if err != nil {
		return planned{}, err
	}
	enabled := false
	for _, in := range installs {
		if in.ItemID == it.ID && in.Enabled {
			enabled = true
		}
	}
	if enabled == on {
		return planned{project: p.ID}, nil
	}
	state := map[bool]string{true: "on", false: "off"}
	always := ""
	if on {
		always = "Always asks you: turning on a Library item adds tools to every agent of the project"
		if len(it.Secrets) > 0 {
			always += "; its keys are set in Settings, never by me"
		}
	}
	return planned{title: fmt.Sprintf("Turn %s %s in %s", state[on], it.Name, p.Name), project: p.ID, always: always,
		ops:     []op{{Kind: opLibrary, ProjectID: p.ID, ItemID: it.ID, On: &on}},
		changes: []Change{{Label: kindLabel(it.Kind) + " " + it.Name, From: state[!on], To: state[on]}}}, nil
}

func kindLabel(kind string) string {
	switch kind {
	case "skill":
		return "Skill"
	case "mcp":
		return "MCP server"
	case "tool":
		return "Tool"
	}
	return kind
}

func (m *Manager) planTask(p store.Project, args map[string]any) (planned, error) {
	title := argString(args, "title")
	if title == "" {
		return planned{}, errors.New("the task needs a title")
	}
	body := map[string]any{"title": title, "description": argString(args, "description")}
	changes := []Change{{Label: "Title", To: title}}
	if d := argString(args, "description"); d != "" {
		changes = append(changes, Change{Label: "Description", To: d})
	}
	if who := argString(args, "assignee"); who != "" {
		agents, err := m.d.DB.ListAgents(p.ID)
		if err != nil {
			return planned{}, err
		}
		a, ok := agentNamed(agents, who)
		if !ok {
			return planned{}, fmt.Errorf("no agent named %q in %s; agents: %s", who, p.Name, agentNames(agents))
		}
		body["assigneeId"] = a.ID
		changes = append(changes, Change{Label: "Assignee", To: a.Name})
	}
	if list, ok := args["done_when"].([]any); ok && len(list) > 0 {
		var items []string
		for _, x := range list {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				items = append(items, strings.TrimSpace(s))
			}
		}
		body["doneWhen"] = items
		changes = append(changes, Change{Label: "Done when", To: strings.Join(items, " · ")})
	}
	return planned{title: "New task in " + p.Name + ": " + cut(title, 80), project: p.ID, direct: true,
		ops: []op{{Kind: opTask, ProjectID: p.ID, Body: normalizeMap(body)}}, changes: changes}, nil
}

// ---- Apply / Drop / Undo ----

// Apply: the user's Apply on a Proposed card.
func (m *Manager) Apply(id int64) (BatchView, error) { return m.applyBatch(id, true, nil) }

// ApplyWithKeys: Apply with the key values the user typed on the card (install_mcp with secrets). Every key the card
// asks for needs a value, or nothing happens and the card stays Proposed. The values are passed to the install and
// never saved with the batch.
func (m *Manager) ApplyWithKeys(id int64, keys map[string]string) (BatchView, error) {
	return m.applyBatch(id, true, keys)
}

// applyBatch applies a Proposed batch, op by op, stopping at the first failure (the card says what failed).
// byUser: the user's Apply (it goes into the next turn's notes).
func (m *Manager) applyBatch(id int64, byUser bool, keys map[string]string) (BatchView, error) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	b, ops, err := m.loadBatch(id, store.BatchProposed)
	if err != nil {
		return BatchView{}, err
	}
	var missing []string
	for _, k := range keysOf(ops) {
		if strings.TrimSpace(keys[k]) == "" {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return BatchView{}, fmt.Errorf("type a value for %s", strings.Join(missing, ", "))
	}
	b.Status = store.BatchApplied
	for i := range ops {
		if err := m.applyOp(&ops[i], keys); err != nil {
			b.Status, b.Error = store.BatchFailed, err.Error()
			break
		}
	}
	data, _ := json.Marshal(ops)
	b.Ops = string(data)
	if ok, err := m.d.DB.SaveAssistantBatch(b, store.BatchProposed, true); err != nil {
		return BatchView{}, err
	} else if !ok {
		return BatchView{}, ErrBatchState
	}
	if byUser {
		m.noteForNextTurn(b, "applied")
	}
	return m.publishBatch(id), nil
}

// Drop: the user's Drop on a Proposed card.
func (m *Manager) Drop(id int64) (BatchView, error) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	b, _, err := m.loadBatch(id, store.BatchProposed)
	if err != nil {
		return BatchView{}, err
	}
	b.Status = store.BatchDropped
	if ok, err := m.d.DB.SaveAssistantBatch(b, store.BatchProposed, true); err != nil {
		return BatchView{}, err
	} else if !ok {
		return BatchView{}, ErrBatchState
	}
	m.noteForNextTurn(b, "dropped")
	return m.publishBatch(id), nil
}

// Undo puts back an applied batch, last op first. An op whose values changed since is refused, with the reason; the
// batch stays applied then (nothing is half undone: the checks run before any write).
func (m *Manager) Undo(id int64) (BatchView, error) {
	m.changeMu.Lock()
	defer m.changeMu.Unlock()
	b, ops, err := m.loadBatch(id, store.BatchApplied)
	if err != nil {
		return BatchView{}, err
	}
	for i := len(ops) - 1; i >= 0; i-- {
		if err := m.canUndo(ops[i]); err != nil {
			return BatchView{}, fmt.Errorf("cannot undo: %w", err)
		}
	}
	for i := len(ops) - 1; i >= 0; i-- {
		if err := m.undoOp(ops[i]); err != nil {
			b.Error = "Undo failed: " + err.Error()
			m.d.DB.SaveAssistantBatch(b, store.BatchApplied, false)
			m.publishBatch(id)
			return BatchView{}, fmt.Errorf("undo failed: %w", err)
		}
	}
	b.Status, b.Error = store.BatchUndone, ""
	if ok, err := m.d.DB.SaveAssistantBatch(b, store.BatchApplied, true); err != nil {
		return BatchView{}, err
	} else if !ok {
		return BatchView{}, ErrBatchState
	}
	m.noteForNextTurn(b, "undone")
	return m.publishBatch(id), nil
}

func (m *Manager) loadBatch(id int64, want string) (store.AssistantBatch, []op, error) {
	b, err := m.d.DB.GetAssistantBatch(id)
	if err != nil {
		return b, nil, err
	}
	if b.Status != want {
		return b, nil, ErrBatchState
	}
	var ops []op
	if err := json.Unmarshal([]byte(b.Ops), &ops); err != nil {
		return b, nil, err
	}
	return b, ops, nil
}

// noteForNextTurn: the user's decision goes into the next run's turn ("Since your last turn").
func (m *Manager) noteForNextTurn(b store.AssistantBatch, what string) {
	m.mu.Lock()
	m.notes = append(m.notes, fmt.Sprintf("#%d %s: the user %s it.", b.ID, b.Title, what))
	m.mu.Unlock()
}

// api calls the app's route; a non-2xx answer becomes the route's own error text.
func (m *Manager) api(method, path string, body any) ([]byte, error) {
	if m.d.APIDo == nil {
		return nil, errors.New("changes are not available")
	}
	status, out := m.d.APIDo(method, path, body)
	if status >= 200 && status < 300 {
		return out, nil
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(out, &e) == nil && e.Error != "" {
		return nil, errors.New(e.Error)
	}
	return nil, fmt.Errorf("HTTP %d", status)
}

func (m *Manager) applyOp(o *op, secrets map[string]string) error {
	switch o.Kind {
	case opProject:
		p, err := m.d.DB.GetProject(o.ProjectID)
		if err != nil {
			return err
		}
		body := projectBody(p)
		o.Before = pick(body, o.Set)
		for k, v := range o.Set {
			body[k] = v
		}
		if _, err := m.api("PUT", fmt.Sprintf("/api/projects/%d", o.ProjectID), body); err != nil {
			return err
		}
		if p, err = m.d.DB.GetProject(o.ProjectID); err == nil {
			o.After = pick(projectBody(p), o.Set)
		}
		return nil
	case opAgent:
		a, err := m.d.DB.GetAgent(o.AgentID)
		if err != nil {
			return err
		}
		body := agentBody(a)
		o.Before = pick(body, o.Set)
		for k, v := range o.Set {
			body[k] = v
		}
		if _, err := m.api("PUT", fmt.Sprintf("/api/agents/%d", o.AgentID), body); err != nil {
			return err
		}
		if a, err = m.d.DB.GetAgent(o.AgentID); err == nil {
			o.After = pick(agentBody(a), o.Set)
		}
		return nil
	case opAddAgent:
		out, err := m.api("POST", fmt.Sprintf("/api/projects/%d/agents", o.ProjectID), o.Body)
		if err != nil {
			return err
		}
		o.CreatedID = idOf(out)
		return nil
	case opTask:
		out, err := m.api("POST", fmt.Sprintf("/api/projects/%d/tasks", o.ProjectID), o.Body)
		if err != nil {
			return err
		}
		o.CreatedID = idOf(out)
		return nil
	case opLibrary:
		_, err := m.api("PUT", fmt.Sprintf("/api/projects/%d/library/%d", o.ProjectID, o.ItemID), map[string]any{"installed": *o.On})
		return err
	case opTeam:
		action := "stop"
		if *o.On {
			action = "resume"
		}
		_, err := m.api("POST", fmt.Sprintf("/api/projects/%d/%s", o.ProjectID, action), map[string]any{})
		return err
	}
	return m.applyMore(o, secrets)
}

// canUndo: the state the op left is still there (nobody changed it since).
func (m *Manager) canUndo(o op) error {
	switch o.Kind {
	case opProject:
		p, err := m.d.DB.GetProject(o.ProjectID)
		if err != nil {
			return err
		}
		return sameSince(projectBody(p), o.After, "the project")
	case opAgent:
		a, err := m.d.DB.GetAgent(o.AgentID)
		if err != nil {
			return err
		}
		return sameSince(agentBody(a), o.After, a.Name)
	case opAddAgent:
		a, err := m.d.DB.GetAgent(o.CreatedID)
		if err != nil || a.Deleted {
			return errors.New("the agent no longer exists")
		}
		return nil
	case opTask:
		t, err := m.d.DB.GetTask(o.CreatedID)
		if err != nil {
			return errors.New("the task no longer exists")
		}
		if t.Status != store.StatusQueued {
			return fmt.Errorf("T-%d already started; delete it on the board if you no longer want it", t.Number)
		}
		return nil
	case opLibrary:
		installs, err := m.d.DB.EffectiveInstalls(o.ProjectID)
		if err != nil {
			return err
		}
		enabled := false
		for _, in := range installs {
			if in.ItemID == o.ItemID && in.Enabled {
				enabled = true
			}
		}
		if enabled != *o.On {
			return errors.New("the item was switched again since")
		}
		return nil
	case opTeam:
		p, err := m.d.DB.GetProject(o.ProjectID)
		if err != nil {
			return err
		}
		if !p.Paused != *o.On {
			return errors.New("the team was started or stopped again since")
		}
		return nil
	}
	return m.canUndoMore(o)
}

func (m *Manager) undoOp(o op) error {
	switch o.Kind {
	case opProject:
		p, err := m.d.DB.GetProject(o.ProjectID)
		if err != nil {
			return err
		}
		body := projectBody(p)
		for k, v := range o.Before {
			body[k] = v
		}
		_, err = m.api("PUT", fmt.Sprintf("/api/projects/%d", o.ProjectID), body)
		return err
	case opAgent:
		a, err := m.d.DB.GetAgent(o.AgentID)
		if err != nil {
			return err
		}
		body := agentBody(a)
		for k, v := range o.Before {
			body[k] = v
		}
		_, err = m.api("PUT", fmt.Sprintf("/api/agents/%d", o.AgentID), body)
		return err
	case opAddAgent:
		_, err := m.api("DELETE", fmt.Sprintf("/api/agents/%d", o.CreatedID), nil)
		return err
	case opTask:
		_, err := m.api("DELETE", fmt.Sprintf("/api/tasks/%d", o.CreatedID), nil)
		return err
	case opLibrary:
		_, err := m.api("PUT", fmt.Sprintf("/api/projects/%d/library/%d", o.ProjectID, o.ItemID), map[string]any{"installed": !*o.On})
		return err
	case opTeam:
		action := "resume"
		if *o.On {
			action = "stop"
		}
		_, err := m.api("POST", fmt.Sprintf("/api/projects/%d/%s", o.ProjectID, action), map[string]any{})
		return err
	}
	return m.undoMore(o)
}

// sameSince: every field the op saved still has the saved value.
func sameSince(cur, after map[string]any, what string) error {
	for k, v := range after {
		if !equal(cur[k], v) {
			return fmt.Errorf("%s was changed again since (%s)", what, k)
		}
	}
	return nil
}

// ---- views ----

// View: a batch as the chat draws it.
func (m *Manager) View(b store.AssistantBatch) BatchView {
	v := BatchView{AssistantBatch: b, Changes: []Change{}}
	_ = json.Unmarshal([]byte(b.Changes), &v.Changes)
	if b.Status == store.BatchProposed {
		var ops []op
		if json.Unmarshal([]byte(b.Ops), &ops) == nil {
			v.Keys = keysOf(ops)
		}
	}
	if b.ProjectID != 0 {
		if p, err := m.d.DB.GetProject(b.ProjectID); err == nil {
			v.ProjectName = p.Name
		}
	}
	return v
}

// Batches: the views of the batches the visible chat rows show.
func (m *Manager) Batches(msgs []store.AssistantMessage) []BatchView {
	var ids []int64
	for _, msg := range msgs {
		if msg.BatchID != 0 {
			ids = append(ids, msg.BatchID)
		}
	}
	list, _ := m.d.DB.AssistantBatches(ids)
	out := []BatchView{}
	for _, b := range list {
		out = append(out, m.View(b))
	}
	return out
}

// publishBatch sends the batch's current view to the open pages ("batch") and returns it.
func (m *Manager) publishBatch(id int64) BatchView {
	b, err := m.d.DB.GetAssistantBatch(id)
	if err != nil {
		return BatchView{}
	}
	v := m.View(b)
	m.publish("batch", v)
	return v
}

// ---- small helpers ----

// normalize: a value as it comes back from JSON (numbers float64, slices []any), so values compare by content.
func normalize(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(data, &out) != nil {
		return v
	}
	return out
}

// normalizeMap: normalize for an object
func normalizeMap(m map[string]any) map[string]any {
	if out, ok := normalize(m).(map[string]any); ok {
		return out
	}
	return m
}

func equal(a, b any) bool {
	x, _ := json.Marshal(normalize(a))
	y, _ := json.Marshal(normalize(b))
	return string(x) == string(y)
}

// pick: the values of body for the keys of set
func pick(body, set map[string]any) map[string]any {
	out := map[string]any{}
	for k := range set {
		out[k] = body[k]
	}
	return out
}

func hasAny(args map[string]any, keys ...string) bool {
	for _, k := range keys {
		if _, ok := args[k]; ok {
			return true
		}
	}
	return false
}

func hasKey(m map[string]any, k string) bool { _, ok := m[k]; return ok }

func toFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	}
	return 0
}

// show: a value on a card
func show(v any) string {
	switch x := v.(type) {
	case nil:
		return "(none)"
	case string:
		if x == "" {
			return "(empty)"
		}
		return x
	case bool:
		if x {
			return "on"
		}
		return "off"
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	data, _ := json.Marshal(v)
	return string(data)
}

func idOf(body []byte) int64 {
	var x struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(body, &x)
	return x.ID
}
