package assistant

// changes_more.go: the assistant's change tools for stages, recurring tasks, folders and new Library items (MCP
// servers, skills). Same model as changes.go: the plan writes the card from the current state, Apply / Undo go through
// the app's own routes, Undo only while nobody changed the values since. Claude accounts and keys stay with the user.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// more op kinds
const (
	opStages     = "stages"      // the project's own columns (PUT /api/projects/{id}/stages), the whole list
	opRecAdd     = "recurring+"  // POST /api/projects/{id}/recurring
	opRecSet     = "recurring"   // PUT /api/recurring/{id}
	opRecDel     = "recurring-"  // DELETE /api/recurring/{id}
	opFolderAdd  = "folder+"     // PUT /api/projects/{id} with one folder more
	opFolderSet  = "folder"      // PUT /api/projects/{id} with a folder changed
	opFolderDel  = "folder-"     // PUT /api/projects/{id} without the folder
	opInstallMCP = "install_mcp" // POST /api/library/install-mcp (published + on in the project)
	opInstallSk  = "install_skill"
)

const askFolders = "Always asks you: agents read and write in a project's folders"
const askInstall = "Always asks you: a new Library item adds tools (and, for a local MCP server, a command that runs) to every agent of the project"

// ---- stages ----

// stageRow: a stage as the plan and Undo compare it (by name; ids change when a stage is removed and added back)
type stageRow struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	AgentIDs []int64 `json:"agentIds"`
}

func (m *Manager) stageRows(pid int64) ([]stageRow, error) {
	list, err := m.d.DB.ListStages(pid)
	if err != nil {
		return nil, err
	}
	out := []stageRow{}
	for _, s := range list {
		ids := s.AgentIDs
		if ids == nil {
			ids = []int64{}
		}
		out = append(out, stageRow{Name: s.Name, Kind: s.Kind, AgentIDs: ids})
	}
	return out, nil
}

// stagesBody: the PUT body for rows, keeping the id of each stage that already exists by that name
func (m *Manager) stagesBody(pid int64, rows []stageRow) (map[string]any, error) {
	cur, err := m.d.DB.ListStages(pid)
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	for _, r := range rows {
		var id int64
		for _, c := range cur {
			if strings.EqualFold(c.Name, r.Name) {
				id = c.ID
			}
		}
		list = append(list, map[string]any{"id": id, "name": r.Name, "kind": r.Kind, "agentIds": r.AgentIDs})
	}
	if list == nil {
		list = []map[string]any{}
	}
	return map[string]any{"stages": list}, nil
}

func (m *Manager) planStages(pid int64, pname string, args map[string]any) (planned, error) {
	raw, ok := args["stages"].([]any)
	if !ok {
		return planned{}, errors.New("stages must be a list (empty = no own columns)")
	}
	agents, err := m.d.DB.ListAgents(pid)
	if err != nil {
		return planned{}, err
	}
	var want []stageRow
	var problems []string
	seen := map[string]bool{}
	for i, x := range raw {
		s, ok := x.(map[string]any)
		if !ok {
			problems = append(problems, fmt.Sprintf("stage %d must be an object", i+1))
			continue
		}
		row := stageRow{Name: strings.TrimSpace(argString(s, "name")), Kind: strings.TrimSpace(argString(s, "kind")), AgentIDs: []int64{}}
		if row.Kind == "" {
			row.Kind = "work"
		}
		if row.Name == "" {
			problems = append(problems, fmt.Sprintf("stage %d needs a name", i+1))
		} else if seen[strings.ToLower(row.Name)] {
			problems = append(problems, "two stages named "+row.Name)
		}
		seen[strings.ToLower(row.Name)] = true
		if row.Kind != "work" && row.Kind != "check" {
			problems = append(problems, fmt.Sprintf("%s: kind is work or check", row.Name))
		}
		names, _ := s["agents"].([]any)
		for _, n := range names {
			a, ok := agentNamed(agents, fmt.Sprint(n))
			if !ok {
				problems = append(problems, fmt.Sprintf("%s: no agent named %q", row.Name, fmt.Sprint(n)))
				continue
			}
			row.AgentIDs = append(row.AgentIDs, a.ID)
		}
		want = append(want, row)
	}
	if len(want) > 12 {
		problems = append(problems, "at most 12 stages")
	}
	if len(problems) > 0 {
		return planned{}, errors.New(strings.Join(problems, "; "))
	}
	if want == nil {
		want = []stageRow{}
	}
	cur, err := m.stageRows(pid)
	if err != nil {
		return planned{}, err
	}
	if equal(cur, want) {
		return planned{project: pid}, nil
	}
	who := func(ids []int64) string {
		if len(ids) == 0 {
			return "no agents"
		}
		var n []string
		for _, id := range ids {
			n = append(n, showAgentField(agents, "parentId", float64(id)))
		}
		return strings.Join(n, ", ")
	}
	line := func(r stageRow) string { return r.Kind + " · " + who(r.AgentIDs) }
	names := func(rows []stageRow) string {
		if len(rows) == 0 {
			return "(none)"
		}
		var n []string
		for _, r := range rows {
			n = append(n, r.Name)
		}
		return strings.Join(n, " → ")
	}
	changes := []Change{{Label: "Own columns", From: names(cur), To: names(want)}}
	for _, w := range want {
		i := slices.IndexFunc(cur, func(c stageRow) bool { return strings.EqualFold(c.Name, w.Name) })
		switch {
		case i < 0:
			changes = append(changes, Change{Label: w.Name + " (new)", To: line(w)})
		case !equal(stageRow{Kind: cur[i].Kind, AgentIDs: cur[i].AgentIDs}, stageRow{Kind: w.Kind, AgentIDs: w.AgentIDs}):
			changes = append(changes, Change{Label: w.Name, From: line(cur[i]), To: line(w)})
		}
	}
	for _, c := range cur {
		if !slices.ContainsFunc(want, func(w stageRow) bool { return strings.EqualFold(c.Name, w.Name) }) {
			changes = append(changes, Change{Label: c.Name, From: line(c), To: "removed (refused while it has tasks)"})
		}
	}
	return planned{title: "Change the columns of " + pname, project: pid,
		ops: []op{{Kind: opStages, ProjectID: pid, Set: map[string]any{"stages": normalize(want)}}}, changes: changes}, nil
}

func rowsOf(v any) []stageRow {
	var rows []stageRow
	data, _ := json.Marshal(v)
	_ = json.Unmarshal(data, &rows)
	return rows
}

// ---- recurring tasks ----

var dayBits = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
	"sunday": 0, "monday": 1, "tuesday": 2, "wednesday": 3, "thursday": 4, "friday": 5, "saturday": 6}

// scheduleArg: the tool's schedule object -> the API's schedule.Spec JSON (the route validates the rest)
func scheduleArg(v any) (map[string]any, error) {
	s, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("schedule must be an object {kind, every_hours | at, weekdays}")
	}
	kind := strings.TrimSpace(argString(s, "kind"))
	out := map[string]any{"kind": kind, "everyHours": 0, "at": "", "weekdays": 0}
	switch kind {
	case "every_hours":
		out["everyHours"] = toFloat(s["every_hours"])
	case "daily":
		out["at"] = strings.TrimSpace(argString(s, "at"))
	case "weekly":
		out["at"] = strings.TrimSpace(argString(s, "at"))
		mask := 0
		days, _ := s["weekdays"].([]any)
		for _, d := range days {
			bit, ok := dayBits[strings.ToLower(strings.TrimSpace(fmt.Sprint(d)))]
			if !ok {
				return nil, fmt.Errorf("unknown day %q (use mon, tue, wed, thu, fri, sat, sun)", fmt.Sprint(d))
			}
			mask |= 1 << bit
		}
		out["weekdays"] = mask
	default:
		return nil, errors.New("schedule.kind is every_hours, daily or weekly")
	}
	return normalizeMap(out), nil
}

// showSchedule: a schedule as the card shows it
func showSchedule(v any) string {
	s, _ := normalize(v).(map[string]any)
	switch s["kind"] {
	case "every_hours":
		return fmt.Sprintf("every %v h", s["everyHours"])
	case "daily":
		return fmt.Sprintf("daily at %v", s["at"])
	case "weekly":
		mask := int(toFloat(s["weekdays"]))
		var d []string
		for i, n := range []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"} {
			if mask&(1<<i) != 0 {
				d = append(d, n)
			}
		}
		return fmt.Sprintf("%s at %v", strings.Join(d, ", "), s["at"])
	}
	return show(v)
}

// recBody: the fields PUT /api/recurring/{id} replaces
func recBody(title, desc string, assignee *int64, sched any, auto, enabled bool) map[string]any {
	var a int64
	if assignee != nil {
		a = *assignee
	}
	return normalizeMap(map[string]any{"title": title, "description": desc, "assigneeId": a, "schedule": sched,
		"autoAccept": auto, "enabled": enabled})
}

func (m *Manager) recBodyOf(id int64) (map[string]any, error) {
	r, err := m.d.DB.GetRecurring(id)
	if err != nil {
		return nil, err
	}
	return recBody(r.Title, r.Description, r.AssigneeID, r.Schedule, r.AutoAccept, r.Enabled), nil
}

var recFields = []struct{ arg, api, label string }{
	{"title", "title", "Title"},
	{"description", "description", "Description"},
	{"assignee", "assigneeId", "Assignee"},
	{"schedule", "schedule", "Schedule"},
	{"auto_accept", "autoAccept", "Accept automatically"},
	{"enabled", "enabled", "On"},
}

// recValues: the tool's recurring fields -> API values (the assignee by name; "" / "-" = the first stage)
func (m *Manager) recValues(pid int64, args map[string]any) (map[string]any, error) {
	agents, err := m.d.DB.ListAgents(pid)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	var problems []string
	for _, f := range recFields {
		v, ok := args[f.arg]
		if !ok || v == nil {
			continue
		}
		switch f.api {
		case "assigneeId":
			s := strings.TrimSpace(fmt.Sprint(v))
			if s == "" || noOne(s) || strings.EqualFold(s, "first stage") {
				out[f.api] = float64(0)
				continue
			}
			a, ok := agentNamed(agents, s)
			if !ok {
				problems = append(problems, fmt.Sprintf("assignee: no agent named %q", s))
				continue
			}
			out[f.api] = float64(a.ID)
		case "schedule":
			sc, err := scheduleArg(v)
			if err != nil {
				problems = append(problems, err.Error())
				continue
			}
			out[f.api] = sc
		case "autoAccept", "enabled":
			b, ok := v.(bool)
			if !ok {
				problems = append(problems, f.arg+" must be true or false")
				continue
			}
			out[f.api] = b
		default:
			s, ok := v.(string)
			if !ok {
				problems = append(problems, f.arg+" must be text")
				continue
			}
			out[f.api] = strings.TrimSpace(s)
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return out, nil
}

func (m *Manager) showRec(pid int64, api string, v any) string {
	switch api {
	case "assigneeId":
		if toFloat(v) == 0 {
			return "the first stage / nobody"
		}
		agents, _ := m.d.DB.ListAgents(pid)
		return showAgentField(agents, "parentId", v)
	case "schedule":
		return showSchedule(v)
	}
	return show(v)
}

// findRecurring: "R-3", "3" or the title
func (m *Manager) findRecurring(pid int64, ref string) (int64, string, error) {
	list, err := m.d.DB.ListRecurring(pid)
	if err != nil {
		return 0, "", err
	}
	ref = strings.TrimSpace(ref)
	num := strings.TrimPrefix(strings.ToUpper(ref), "R-")
	for _, r := range list {
		if fmt.Sprint(r.ID) == num || strings.EqualFold(r.Title, ref) {
			return r.ID, r.Title, nil
		}
	}
	var names []string
	for _, r := range list {
		names = append(names, fmt.Sprintf("R-%d %s", r.ID, r.Title))
	}
	return 0, "", fmt.Errorf("no recurring task %q in the project; there are: %s", ref, strings.Join(names, "; "))
}

func (m *Manager) planRecurring(pid int64, pname, tool string, args map[string]any) (planned, error) {
	switch tool {
	case "create_recurring":
		vals, err := m.recValues(pid, args)
		if err != nil {
			return planned{}, err
		}
		if s, _ := vals["title"].(string); s == "" {
			return planned{}, errors.New("title is required")
		}
		if _, ok := vals["schedule"]; !ok {
			return planned{}, errors.New("schedule is required")
		}
		body := map[string]any{"description": "", "assigneeId": float64(0), "autoAccept": false, "enabled": true}
		for k, v := range vals {
			body[k] = v
		}
		var changes []Change
		for _, f := range recFields {
			if f.api == "enabled" {
				continue
			}
			if s, ok := body[f.api].(string); ok && s == "" {
				continue
			}
			changes = append(changes, Change{Label: f.label, To: m.showRec(pid, f.api, body[f.api])})
		}
		return planned{title: "New recurring task in " + pname + ": " + cut(body["title"].(string), 60), project: pid,
			ops: []op{{Kind: opRecAdd, ProjectID: pid, Body: normalizeMap(body)}}, changes: changes}, nil
	case "update_recurring":
		id, title, err := m.findRecurring(pid, argString(args, "recurring"))
		if err != nil {
			return planned{}, err
		}
		vals, err := m.recValues(pid, args)
		if err != nil {
			return planned{}, err
		}
		if len(vals) == 0 {
			return planned{}, errors.New("give at least one field to change: title, description, assignee, schedule, auto_accept, enabled")
		}
		cur, err := m.recBodyOf(id)
		if err != nil {
			return planned{}, err
		}
		set := map[string]any{}
		var changes []Change
		for _, f := range recFields {
			v, ok := vals[f.api]
			if !ok || equal(cur[f.api], v) {
				continue
			}
			set[f.api] = normalize(v)
			changes = append(changes, Change{Label: f.label, From: m.showRec(pid, f.api, cur[f.api]), To: m.showRec(pid, f.api, v)})
		}
		return planned{title: fmt.Sprintf("Change R-%d %s (%s)", id, cut(title, 50), pname), project: pid,
			ops: []op{{Kind: opRecSet, ProjectID: pid, ItemID: id, Set: set}}, changes: changes}, nil
	default: // delete_recurring
		id, title, err := m.findRecurring(pid, argString(args, "recurring"))
		if err != nil {
			return planned{}, err
		}
		return planned{title: fmt.Sprintf("Delete R-%d %s (%s)", id, cut(title, 50), pname), project: pid,
			ops:     []op{{Kind: opRecDel, ProjectID: pid, ItemID: id}},
			changes: []Change{{Label: "Recurring task", From: title, To: "deleted (the tasks it made stay)"}}}, nil
	}
}

// ---- folders ----

func folderRows(pid int64, m *Manager) ([]map[string]any, error) {
	p, err := m.d.DB.GetProject(pid)
	if err != nil {
		return nil, err
	}
	out := []map[string]any{}
	for _, f := range p.Folders {
		out = append(out, map[string]any{"id": float64(f.ID), "name": f.Name, "path": f.Path, "context": f.Context})
	}
	return out, nil
}

func (m *Manager) findFolder(pid int64, ref string) (map[string]any, error) {
	rows, err := folderRows(pid, m)
	if err != nil {
		return nil, err
	}
	ref = strings.TrimSpace(ref)
	for _, f := range rows {
		if strings.EqualFold(f["name"].(string), ref) || f["path"] == ref {
			return f, nil
		}
	}
	var names []string
	for _, f := range rows {
		names = append(names, fmt.Sprint(f["name"]))
	}
	return nil, fmt.Errorf("no folder %q in the project; folders: %s", ref, strings.Join(names, ", "))
}

func (m *Manager) planFolder(pid int64, pname, tool string, args map[string]any) (planned, error) {
	switch tool {
	case "add_folder":
		name, path := argString(args, "name"), argString(args, "path")
		if path == "" {
			return planned{}, errors.New("path is required (an absolute path; a missing folder is created)")
		}
		body := map[string]any{"name": name, "path": path, "context": argString(args, "context")}
		changes := []Change{{Label: "Folder", To: path}}
		if name != "" {
			changes = append(changes, Change{Label: "Name", To: name})
		}
		if c := argString(args, "context"); c != "" {
			changes = append(changes, Change{Label: "Folder context", To: c})
		}
		return planned{title: "Add a folder to " + pname, project: pid, always: askFolders,
			ops: []op{{Kind: opFolderAdd, ProjectID: pid, Body: normalizeMap(body)}}, changes: changes}, nil
	case "update_folder":
		f, err := m.findFolder(pid, argString(args, "folder"))
		if err != nil {
			return planned{}, err
		}
		set := map[string]any{}
		var changes []Change
		always := ""
		for _, k := range []struct{ arg, label string }{{"name", "Name"}, {"path", "Path"}, {"context", "Folder context"}} {
			v, ok := args[k.arg].(string)
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			if v == f[k.arg] || (k.arg != "context" && v == "") {
				continue
			}
			if k.arg == "path" {
				always = askFolders
			}
			set[k.arg] = v
			changes = append(changes, Change{Label: f["name"].(string) + " · " + k.label, From: show(f[k.arg]), To: show(v)})
		}
		return planned{title: "Change the folder " + f["name"].(string) + " (" + pname + ")", project: pid, always: always,
			ops: []op{{Kind: opFolderSet, ProjectID: pid, ItemID: int64(toFloat(f["id"])), Set: set}}, changes: changes}, nil
	default: // remove_folder
		f, err := m.findFolder(pid, argString(args, "folder"))
		if err != nil {
			return planned{}, err
		}
		rows, _ := folderRows(pid, m)
		if len(rows) < 2 {
			return planned{}, errors.New("a project needs at least one folder")
		}
		return planned{title: "Remove the folder " + f["name"].(string) + " from " + pname, project: pid, always: askFolders,
			ops: []op{{Kind: opFolderDel, ProjectID: pid, ItemID: int64(toFloat(f["id"]))}},
			changes: []Change{{Label: "Folder " + f["name"].(string), From: f["path"].(string),
				To: "removed from the project (the files stay on disk; its agents move to the first folder)"}}}, nil
	}
}

// putFolders: PUT /api/projects/{id} with the project's fields and this folder list
func (m *Manager) putFolders(pid int64, rows []map[string]any) error {
	p, err := m.d.DB.GetProject(pid)
	if err != nil {
		return err
	}
	body := projectBody(p)
	body["folders"] = rows
	_, err = m.api("PUT", fmt.Sprintf("/api/projects/%d", pid), body)
	return err
}

// ---- new Library items ----

var repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// keyNameRe / headerNameRe: a key's name for install_mcp (an environment variable, or a remote server's header)
var keyNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
var headerNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func (m *Manager) planInstall(pid int64, pname, tool string, args map[string]any) (planned, error) {
	name := argString(args, "name")
	if tool == "install_skill" {
		repo, skill := argString(args, "repo"), argString(args, "skill")
		if !repoRe.MatchString(repo) || skill == "" {
			return planned{}, errors.New("repo is owner/repo on GitHub and skill the skill's folder name in it")
		}
		if name == "" {
			name = skill
		}
		if err := m.freeName("skill", name); err != nil {
			return planned{}, err
		}
		return planned{title: "Add the skill " + name + " to " + pname, project: pid, always: askInstall,
			ops: []op{{Kind: opInstallSk, ProjectID: pid, Body: map[string]any{"repo": repo, "skillId": skill, "name": name}}},
			changes: []Change{{Label: "Skill", To: name}, {Label: "From GitHub", To: repo + " · " + skill},
				{Label: "In " + pname, To: "on"}}}, nil
	}
	kind := argString(args, "kind")
	if name == "" {
		return planned{}, errors.New("name is required")
	}
	if d := argString(args, "description"); d == "" || len([]rune(d)) > 300 {
		return planned{}, errors.New("description is required: what the server gives the agents, 1-300 characters")
	}
	if err := m.freeName("mcp", name); err != nil {
		return planned{}, err
	}
	var argv []string
	if list, ok := args["args"].([]any); ok {
		for _, a := range list {
			argv = append(argv, fmt.Sprint(a))
		}
	}
	var keys []string
	if list, ok := args["secrets"].([]any); ok {
		for _, k := range list {
			k := strings.TrimSpace(fmt.Sprint(k))
			if kind == "remote" && !headerNameRe.MatchString(k) {
				return planned{}, fmt.Errorf("the header name %q is not valid: only its name (e.g. Authorization, X-Api-Key), never the value", k)
			}
			if kind != "remote" && !keyNameRe.MatchString(k) {
				return planned{}, fmt.Errorf("the key name %q is not valid: letters, digits and _ (e.g. GITHUB_TOKEN); only names, never values", k)
			}
			if !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
		}
	}
	body := map[string]any{"name": name, "description": argString(args, "description"), "kind": kind,
		"command": argString(args, "command"), "args": argv, "url": argString(args, "url"), "projectId": pid, "secrets": keys}
	changes := []Change{{Label: "MCP server", To: name}}
	switch kind {
	case "local":
		if body["command"] == "" {
			return planned{}, errors.New("a local server needs command (e.g. npx) and args")
		}
		changes = append(changes, Change{Label: "Runs", To: strings.TrimSpace(body["command"].(string) + " " + strings.Join(argv, " "))})
	case "remote":
		if u := body["url"].(string); !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			return planned{}, errors.New("a remote server needs its url (https://...)")
		}
		changes = append(changes, Change{Label: "URL", To: body["url"].(string)})
	default:
		return planned{}, errors.New("kind is local (a command) or remote (a url)")
	}
	if len(keys) > 0 {
		changes = append(changes, Change{Label: "Keys", To: strings.Join(keys, ", ") + " (you type them below)"})
	}
	changes = append(changes, Change{Label: "In " + pname, To: "on (tested first)"})
	return planned{title: "Add the MCP server " + name + " to " + pname, project: pid, always: askInstall,
		ops: []op{{Kind: opInstallMCP, ProjectID: pid, Body: normalizeMap(body)}}, changes: changes}, nil
}

// freeName: a new Library item needs a name no item of its kind has (an existing one is turned on instead)
func (m *Manager) freeName(kind, name string) error {
	items, err := m.d.DB.ListLibraryItems("")
	if err != nil {
		return err
	}
	for _, it := range items {
		if it.Kind == kind && strings.EqualFold(it.Name, name) {
			return fmt.Errorf("the Library already has %s %q: use set_library_item to turn it on", kindLabel(kind), it.Name)
		}
	}
	return nil
}

// ---- apply / undo of these ops (called from applyOp / canUndo / undoOp) ----

func (m *Manager) applyMore(o *op, secrets map[string]string) error {
	switch o.Kind {
	case opStages:
		cur, err := m.stageRows(o.ProjectID)
		if err != nil {
			return err
		}
		o.Before = map[string]any{"stages": normalize(cur)}
		body, err := m.stagesBody(o.ProjectID, rowsOf(o.Set["stages"]))
		if err != nil {
			return err
		}
		if _, err := m.api("PUT", fmt.Sprintf("/api/projects/%d/stages", o.ProjectID), body); err != nil {
			return err
		}
		after, _ := m.stageRows(o.ProjectID)
		o.After = map[string]any{"stages": normalize(after)}
		return nil
	case opRecAdd:
		out, err := m.api("POST", fmt.Sprintf("/api/projects/%d/recurring", o.ProjectID), o.Body)
		if err != nil {
			return err
		}
		o.CreatedID = idOf(out)
		return nil
	case opRecSet:
		body, err := m.recBodyOf(o.ItemID)
		if err != nil {
			return err
		}
		o.Before = pick(body, o.Set)
		for k, v := range o.Set {
			body[k] = v
		}
		if _, err := m.api("PUT", fmt.Sprintf("/api/recurring/%d", o.ItemID), body); err != nil {
			return err
		}
		if b, err := m.recBodyOf(o.ItemID); err == nil {
			o.After = pick(b, o.Set)
		}
		return nil
	case opRecDel:
		body, err := m.recBodyOf(o.ItemID)
		if err != nil {
			return err
		}
		o.Before = body
		_, err = m.api("DELETE", fmt.Sprintf("/api/recurring/%d", o.ItemID), nil)
		return err
	case opFolderAdd:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		f := map[string]any{"id": 0}
		for k, v := range o.Body {
			f[k] = v
		}
		if err := m.putFolders(o.ProjectID, append(rows, f)); err != nil {
			return err
		}
		after, _ := folderRows(o.ProjectID, m)
		known := map[float64]bool{}
		for _, r := range rows {
			known[r["id"].(float64)] = true
		}
		for _, r := range after {
			if !known[r["id"].(float64)] {
				o.CreatedID = int64(r["id"].(float64))
			}
		}
		return nil
	case opFolderSet:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(rows, func(r map[string]any) bool { return int64(r["id"].(float64)) == o.ItemID })
		if i < 0 {
			return errors.New("the folder no longer exists")
		}
		o.Before = pick(rows[i], o.Set)
		for k, v := range o.Set {
			rows[i][k] = v
		}
		if err := m.putFolders(o.ProjectID, rows); err != nil {
			return err
		}
		if after, err := m.findFolderID(o.ProjectID, o.ItemID); err == nil {
			o.After = pick(after, o.Set)
		}
		return nil
	case opFolderDel:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(rows, func(r map[string]any) bool { return int64(r["id"].(float64)) == o.ItemID })
		if i < 0 {
			return errors.New("the folder no longer exists")
		}
		agents, _ := m.d.DB.ListAgents(o.ProjectID)
		var on []any
		for _, a := range agents {
			if a.FolderID != nil && *a.FolderID == o.ItemID {
				on = append(on, float64(a.ID))
			}
		}
		o.Before = map[string]any{"folder": rows[i], "position": float64(i), "agents": on}
		return m.putFolders(o.ProjectID, slices.Delete(rows, i, i+1))
	case opInstallMCP:
		// the key values typed on the card go only into this request (the library keeps them as the project's
		// secrets); the op saved with the batch never holds them
		body := maps.Clone(o.Body)
		if len(secrets) > 0 {
			body["secretValues"] = secrets
		}
		out, err := m.api("POST", "/api/library/install-mcp", body)
		if err != nil {
			return err
		}
		o.ItemID = idOf(out)
		return nil
	case opInstallSk:
		out, err := m.api("POST", "/api/library/skills/prepare", map[string]any{"kind": "github", "repo": o.Body["repo"], "skillId": o.Body["skillId"]})
		if err != nil {
			return err
		}
		var prep struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(out, &prep)
		if prep.Token == "" {
			return errors.New("the skill could not be prepared")
		}
		out, err = m.api("POST", "/api/library/skills/install", map[string]any{"token": prep.Token, "name": o.Body["name"], "projectId": o.ProjectID})
		if err != nil {
			m.api("DELETE", "/api/library/skills/prepare/"+prep.Token, nil)
			return err
		}
		o.ItemID = idOf(out)
		return nil
	}
	return fmt.Errorf("unknown change %q", o.Kind)
}

func (m *Manager) findFolderID(pid, id int64) (map[string]any, error) {
	rows, err := folderRows(pid, m)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if int64(r["id"].(float64)) == id {
			return r, nil
		}
	}
	return nil, errors.New("the folder no longer exists")
}

func (m *Manager) canUndoMore(o op) error {
	switch o.Kind {
	case opStages:
		cur, err := m.stageRows(o.ProjectID)
		if err != nil {
			return err
		}
		if !equal(cur, o.After["stages"]) {
			return errors.New("the columns were changed again since")
		}
		return nil
	case opRecAdd:
		if _, err := m.d.DB.GetRecurring(o.CreatedID); err != nil {
			return errors.New("the recurring task no longer exists")
		}
		return nil
	case opRecSet:
		cur, err := m.recBodyOf(o.ItemID)
		if err != nil {
			return errors.New("the recurring task no longer exists")
		}
		return sameSince(cur, o.After, "the recurring task")
	case opRecDel:
		return nil
	case opFolderAdd:
		if _, err := m.findFolderID(o.ProjectID, o.CreatedID); err != nil {
			return err
		}
		return nil
	case opFolderSet:
		cur, err := m.findFolderID(o.ProjectID, o.ItemID)
		if err != nil {
			return err
		}
		return sameSince(cur, o.After, "the folder")
	case opFolderDel:
		return nil
	case opInstallMCP, opInstallSk:
		installs, err := m.d.DB.EffectiveInstalls(o.ProjectID)
		if err != nil {
			return err
		}
		for _, in := range installs {
			if in.ItemID == o.ItemID && in.Enabled {
				return nil
			}
		}
		return errors.New("it was already turned off in the project")
	}
	return fmt.Errorf("unknown change %q", o.Kind)
}

func (m *Manager) undoMore(o op) error {
	switch o.Kind {
	case opStages:
		body, err := m.stagesBody(o.ProjectID, rowsOf(o.Before["stages"]))
		if err != nil {
			return err
		}
		_, err = m.api("PUT", fmt.Sprintf("/api/projects/%d/stages", o.ProjectID), body)
		return err
	case opRecAdd:
		_, err := m.api("DELETE", fmt.Sprintf("/api/recurring/%d", o.CreatedID), nil)
		return err
	case opRecSet:
		body, err := m.recBodyOf(o.ItemID)
		if err != nil {
			return err
		}
		for k, v := range o.Before {
			body[k] = v
		}
		_, err = m.api("PUT", fmt.Sprintf("/api/recurring/%d", o.ItemID), body)
		return err
	case opRecDel:
		_, err := m.api("POST", fmt.Sprintf("/api/projects/%d/recurring", o.ProjectID), o.Before)
		return err
	case opFolderAdd:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		rows = slices.DeleteFunc(rows, func(r map[string]any) bool { return int64(r["id"].(float64)) == o.CreatedID })
		return m.putFolders(o.ProjectID, rows)
	case opFolderSet:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if int64(r["id"].(float64)) == o.ItemID {
				for k, v := range o.Before {
					r[k] = v
				}
			}
		}
		return m.putFolders(o.ProjectID, rows)
	case opFolderDel:
		rows, err := folderRows(o.ProjectID, m)
		if err != nil {
			return err
		}
		f, _ := o.Before["folder"].(map[string]any)
		back := map[string]any{"id": 0, "name": f["name"], "path": f["path"], "context": f["context"]}
		pos := min(int(toFloat(o.Before["position"])), len(rows))
		rows = slices.Insert(rows, pos, back)
		if err := m.putFolders(o.ProjectID, rows); err != nil {
			return err
		}
		// its agents go back to it (it has a new id now)
		after, _ := folderRows(o.ProjectID, m)
		var newID float64
		for _, r := range after {
			if r["path"] == f["path"] {
				newID = r["id"].(float64)
			}
		}
		agentIDs, _ := o.Before["agents"].([]any)
		for _, x := range agentIDs {
			a, err := m.d.DB.GetAgent(int64(toFloat(x)))
			if err != nil || newID == 0 {
				continue
			}
			body := agentBody(a)
			body["folderId"] = newID
			if _, err := m.api("PUT", fmt.Sprintf("/api/agents/%d", a.ID), body); err != nil {
				return err
			}
		}
		return nil
	case opInstallMCP, opInstallSk:
		// the item stays in the Library (other projects may use it); it is turned off here
		_, err := m.api("PUT", fmt.Sprintf("/api/projects/%d/library/%d", o.ProjectID, o.ItemID), map[string]any{"installed": false})
		return err
	}
	return fmt.Errorf("unknown change %q", o.Kind)
}
