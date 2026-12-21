package assistant

// tools.go: the MCP backend wrapper (the assistant's token -> Caller.AssistantRunID) and its read / navigation tools
// (the change tools are in changes.go). Every text the
// model gets from the app's data, its API or its log goes through redactText.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hobstack/internal/config"
	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// toolNames: the assistant's read and navigation tools; with changeTools, mcp's assistantTools (the run allows only these).
var toolNames = []string{"get_overview", "get_project", "api_get", "read_help", "search_help", "read_app_log",
	"open_page", "draft_bug_report"}

const (
	apiMaxBytes    = 20 << 10 // api_get answers longer than this are cut
	logDefault     = 100
	logMax         = 200
	textMax        = 300 // a question's or a request's text in get_project
	openTasksShown = 30
)

// apiPrefixes: the read routes api_get may call. A prefix ending in "/" matches anything under it; the others match
// themselves, or themselves followed by "/" or "?".
var apiPrefixes = []string{"/api/projects", "/api/tasks/", "/api/agents/", "/api/library", "/api/needs", "/api/update",
	"/api/info", "/api/accounts", "/api/hooks", "/api/recurring/", "/api/memory"}

// Wrap puts the assistant's tools in front of the app's MCP backend; it must be the outermost wrapper, so the MCP
// server finds AssistantTool on it.
func (m *Manager) Wrap(inner mcp.Backend) mcp.Backend { return &backend{Backend: inner, m: m} }

type backend struct {
	mcp.Backend
	m *Manager
}

func (b *backend) Resolve(token string) (mcp.Caller, bool) {
	b.m.mu.Lock()
	r, ok := b.m.tokens[token]
	b.m.mu.Unlock()
	if ok {
		return mcp.Caller{AssistantRunID: r.id}, true
	}
	return b.Backend.Resolve(token)
}

func (b *backend) AssistantTool(c mcp.Caller, name string, args map[string]any) (string, error) {
	b.m.mu.Lock()
	r := b.m.cur
	running := r != nil && r.id == c.AssistantRunID
	b.m.mu.Unlock()
	if !running {
		return "", errors.New("this run is no longer running")
	}
	switch name {
	case "get_overview":
		return b.m.overview()
	case "get_project":
		return b.m.project(args["project"])
	case "api_get":
		return b.m.apiGet(argString(args, "path"))
	case "read_help":
		return readHelpWithRoutes(argString(args, "topic"))
	case "search_help":
		return searchHelp(argString(args, "query")), nil
	case "read_app_log":
		return b.m.readLog(args["lines"]), nil
	case "open_page":
		return b.m.openPage(r, argString(args, "route"))
	case "draft_bug_report":
		return b.m.bugReport(r, argString(args, "title"), argString(args, "body"), args["include_log"] == true), nil
	}
	for _, t := range changeTools {
		if name == t {
			return b.m.Change(r.id, name, args)
		}
	}
	return "", fmt.Errorf("unknown tool %q", name)
}

func argString(args map[string]any, key string) string {
	s, _ := args[key].(string)
	return strings.TrimSpace(s)
}

// asJSON: compact JSON for the model, redacted
func asJSON(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return redactText(string(data)), nil
}

func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}

// ---- get_overview ----

func (m *Manager) overview() (string, error) {
	projects, err := m.d.DB.ListProjects()
	if err != nil {
		return "", err
	}
	accounts, err := m.d.DB.Accounts()
	if err != nil {
		return "", err
	}
	accountName := map[int64]string{}
	type acc struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		LastError string `json:"lastError,omitempty"`
		Projects  int    `json:"projects"`
	}
	accs := []acc{{ID: 0, Name: "Default (the logged-in Claude Code)"}}
	for _, a := range accounts {
		accountName[a.ID] = a.Name
		accs = append(accs, acc{ID: a.ID, Name: a.Name, LastError: a.LastError, Projects: a.Projects})
	}
	type proj struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Category    string `json:"category,omitempty"`
		Paused      bool   `json:"paused"`
		PauseReason string `json:"pauseReason,omitempty"`
		NeedsYou    int    `json:"needsYou"` // open questions + access requests
		Account     string `json:"account"`
	}
	out := []proj{}
	for _, p := range projects {
		q, _ := m.d.DB.CountOpenQuestions(p.ID)
		a, _ := m.d.DB.CountOpenAccessRequests(p.ID)
		account := "Default"
		if p.AccountID != nil {
			account = accountName[*p.AccountID]
		}
		out = append(out, proj{ID: p.ID, Name: p.Name, Category: p.Category, Paused: p.Paused, PauseReason: p.PauseReason,
			NeedsYou: q + a, Account: account})
	}
	library := map[string]int{}
	if items, err := m.d.DB.ListLibraryItems(""); err == nil {
		for _, it := range items {
			library[it.Kind]++
		}
	}
	return asJSON(map[string]any{"version": config.Version, "projects": out, "claudeAccounts": accs, "library": library})
}

// ---- get_project ----

// findProject: by numeric id, or by name (case-insensitive)
func (m *Manager) findProject(arg any) (store.Project, error) {
	var id int64
	var name string
	switch v := arg.(type) {
	case float64:
		id = int64(v)
	case int64:
		id = v
	case int:
		id = int64(v)
	case string:
		name = strings.TrimSpace(v)
		if n, err := strconv.ParseInt(name, 10, 64); err == nil {
			id = n
		}
	}
	projects, err := m.d.DB.ListProjects()
	if err != nil {
		return store.Project{}, err
	}
	for _, p := range projects {
		if (id != 0 && p.ID == id) || (name != "" && strings.EqualFold(p.Name, name)) {
			return m.d.DB.GetProject(p.ID) // with its folders
		}
	}
	names := make([]string, len(projects))
	for i, p := range projects {
		names[i] = fmt.Sprintf("%s (%d)", p.Name, p.ID)
	}
	return store.Project{}, fmt.Errorf("no project %v; projects: %s", arg, strings.Join(names, ", "))
}

func (m *Manager) project(arg any) (string, error) {
	p, err := m.findProject(arg)
	if err != nil {
		return "", err
	}
	db := m.d.DB
	account := "Default"
	if p.AccountID != nil {
		if a, err := db.Account(*p.AccountID); err == nil {
			account = a.Name
		}
	}
	folders, _ := db.ListFolders(p.ID)
	folderName := map[int64]string{}
	type folder struct{ Name, Path string }
	fs := []folder{}
	for _, f := range folders {
		folderName[f.ID] = f.Name
		fs = append(fs, folder{f.Name, f.Path})
	}
	agents, _ := db.ListAgents(p.ID)
	agentName := map[int64]string{}
	for _, a := range agents {
		agentName[a.ID] = a.Name
	}
	nameOf := func(id *int64) string {
		if id == nil {
			return ""
		}
		return agentName[*id]
	}
	type agent struct {
		Name     string   `json:"name"`
		Role     string   `json:"role,omitempty"`
		Model    string   `json:"model"`
		Effort   string   `json:"effort,omitempty"`
		Lead     string   `json:"lead,omitempty"` // "" = a root (talks to the user)
		Reviewer string   `json:"reviewer,omitempty"`
		Detached bool     `json:"detached,omitempty"`
		Folder   string   `json:"folder,omitempty"`
		Tools    []string `json:"tools"`
	}
	as := []agent{}
	for _, a := range agents {
		folder := ""
		if a.FolderID != nil {
			folder = folderName[*a.FolderID]
		}
		as = append(as, agent{Name: a.Name, Role: a.Role, Model: a.Model, Effort: a.Effort, Lead: nameOf(a.ParentID),
			Reviewer: nameOf(a.ReviewerID), Detached: a.Detached, Folder: folder, Tools: a.Tools})
	}

	stages, _ := db.ListStages(p.ID)
	type stage struct {
		Name, Kind string
		Agents     []string
	}
	ss := []stage{}
	for _, s := range stages {
		st := stage{Name: s.Name, Kind: s.Kind, Agents: []string{}}
		for _, id := range s.AgentIDs {
			st.Agents = append(st.Agents, agentName[id])
		}
		ss = append(ss, st)
	}

	recurring, _ := db.ListRecurring(p.ID)
	type rec struct {
		ID         int64  `json:"id"`
		Title      string `json:"title"`
		Schedule   any    `json:"schedule"`
		Assignee   string `json:"assignee,omitempty"`
		Enabled    bool   `json:"enabled"`
		AutoAccept bool   `json:"autoAccept"`
		NextRunAt  string `json:"nextRunAt"`
		LastNote   string `json:"lastNote,omitempty"`
	}
	rs := []rec{}
	for _, r := range recurring {
		rs = append(rs, rec{ID: r.ID, Title: r.Title, Schedule: r.Schedule, Assignee: nameOf(r.AssigneeID), Enabled: r.Enabled,
			AutoAccept: r.AutoAccept, NextRunAt: r.NextRunAt.Local().Format(time.RFC3339), LastNote: r.LastNote})
	}

	tasks, _ := db.ListTasks(p.ID)
	counts := map[string]int{}
	ref := map[int64]string{}
	type openTask struct {
		ID       int64  `json:"id"` // for the route #/p/{project}/tasks/{task}
		Ref      string `json:"ref"`
		Title    string `json:"title"`
		Status   string `json:"status"`
		Assignee string `json:"assignee,omitempty"`
	}
	open := []openTask{}
	for _, t := range tasks {
		counts[t.Status]++
		ref[t.ID] = fmt.Sprintf("T-%d", t.Number)
		if t.Status != store.StatusDone && len(open) < openTasksShown {
			open = append(open, openTask{ID: t.ID, Ref: ref[t.ID], Title: t.Title, Status: t.Status, Assignee: agentName[t.AssigneeID]})
		}
	}

	questions, _ := db.ListOpenQuestions(p.ID)
	type question struct{ Agent, Task, Text string }
	qs := []question{}
	for _, q := range questions {
		task := ""
		if q.TaskID != nil {
			task = ref[*q.TaskID]
		}
		qs = append(qs, question{agentName[q.AgentID], task, cut(q.Text, textMax)})
	}
	access, _ := db.ListOpenAccessRequests(p.ID)
	type request struct{ Agent, Tool, Detail string }
	ar := []request{}
	for _, a := range access {
		ar = append(ar, request{agentName[a.AgentID], a.Tool, cut(a.Detail, textMax)})
	}

	failed, _ := db.FailedRuns(p.ID, 5)
	type failedRun struct{ Agent, Task, At, Error string }
	fr := []failedRun{}
	for _, r := range failed {
		fr = append(fr, failedRun{agentName[r.AgentID], ref[r.TaskID], r.StartedAt.Local().Format(time.RFC3339), cut(firstLine(r.Error), textMax)})
	}

	installs, _ := db.EffectiveInstalls(p.ID)
	type install struct {
		Name, Kind           string
		Enabled, FromDefault bool
	}
	is := []install{}
	for _, in := range installs {
		if it, err := db.GetLibraryItem(in.ItemID); err == nil {
			is = append(is, install{it.Name, it.Kind, in.Enabled, in.FromDefault})
		}
	}

	return asJSON(map[string]any{
		"id": p.ID, "name": p.Name, "goal": p.Goal, "context": cut(p.Context, 1000), "category": p.Category,
		"paused": p.Paused, "pauseReason": p.PauseReason, "fullAutonomy": p.Autonomy, "maxParallel": p.MaxParallel,
		"budgetUsd": p.BudgetUSD, "claudeAccount": account, "sessionPerTask": p.TaskSessions, "contextLimit": p.ContextLimit,
		"folders": fs, "agents": as, "stages": ss, "recurring": rs, "taskCounts": counts, "openTasks": open,
		"openQuestions": qs, "accessRequests": ar, "failedRuns": fr, "library": is,
	})
}

// ---- api_get ----

// checkAPIPath refuses what is not one of the UI's read routes.
func checkAPIPath(p string) error {
	route, query, _ := strings.Cut(p, "?")
	decoded, err := url.PathUnescape(route)
	if err != nil {
		return errors.New("the path is not valid")
	}
	low := strings.ToLower(decoded)
	switch {
	case !strings.HasPrefix(route, "/api/") || strings.HasPrefix(route, "//"):
		return errors.New("give a path that starts with /api/, not a full address")
	case strings.Contains(p, "://") || strings.Contains(decoded, "..") || strings.ContainsAny(decoded, `\`):
		return errors.New("the path is not valid")
	case strings.Contains(low, "secret") || strings.Contains(low, "token"):
		return errors.New("paths about secrets or tokens are not readable")
	}
	if q := strings.ToLower(query); strings.Contains(q, "secret") || strings.Contains(q, "token") {
		return errors.New("queries about secrets or tokens are not allowed")
	}
	if reason := refusedRoute(strings.Split(strings.Trim(strings.TrimPrefix(decoded, "/api/"), "/"), "/")); reason != "" {
		return errors.New(reason)
	}
	for _, pre := range apiPrefixes {
		if strings.HasSuffix(pre, "/") {
			if strings.HasPrefix(decoded, pre) {
				return nil
			}
		} else if decoded == pre || strings.HasPrefix(decoded, pre+"/") {
			return nil
		}
	}
	return fmt.Errorf("this path is not readable; allowed: %s", strings.Join(apiPrefixes, ", "))
}

// refusedRoute: the routes under the allowed prefixes that api_get still refuses, by path segment (after /api/).
// "" = allowed.
func refusedRoute(segs []string) string {
	at := func(i int) string {
		if i < len(segs) {
			return segs[i]
		}
		return ""
	}
	switch {
	case segs[len(segs)-1] == "events":
		return "event streams never end; they are not readable"
	case at(0) == "projects" && (at(2) == "raw" || at(2) == "code-file" || at(2) == "avatar"),
		at(0) == "tasks" && at(2) == "file",
		at(0) == "tasks" && at(2) == "changes", // the Edit / Write diffs carry whole file contents
		at(0) == "library" && at(2) == "files",
		at(0) == "library" && at(1) == "skills" && at(2) == "prepare":
		return "file contents are not readable through api_get"
	case at(0) == "library" && at(1) == "registry" && len(segs) == 2,
		at(0) == "library" && at(1) == "skills" && at(2) == "search":
		return "searches on the internet are not available through api_get"
	}
	return ""
}

func (m *Manager) apiGet(path string) (string, error) {
	if err := checkAPIPath(path); err != nil {
		return "", err
	}
	if m.d.APIGet == nil {
		return "", errors.New("the API is not available")
	}
	status, body := m.d.APIGet(path)
	route, _, _ := strings.Cut(path, "?")
	if route == "/api/accounts" || strings.HasPrefix(route, "/api/accounts/") {
		body = dropSecretFields(body)
	}
	text := redactLines(string(body))
	if n := len(text); n > apiMaxBytes {
		cutAt := apiMaxBytes
		for cutAt > 0 && !utf8.RuneStart(text[cutAt]) {
			cutAt--
		}
		text = text[:cutAt] + fmt.Sprintf("\n… cut (%d bytes)", n)
	}
	if status != 200 {
		return fmt.Sprintf("HTTP %d: %s", status, text), nil
	}
	return text, nil
}

// redactLines redacts a body line by line (the log redaction works on lines)
func redactLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = redactText(l)
	}
	return strings.Join(lines, "\n")
}

// dropSecretFields removes, at any depth, the string fields whose key names a token, secret, password or key.
// A body that is not JSON is returned as it is (the redaction still applies).
func dropSecretFields(body []byte) []byte {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return body
	}
	var walk func(any)
	walk = func(x any) {
		switch t := x.(type) {
		case map[string]any:
			for k, val := range t {
				lk := strings.ToLower(k)
				if _, isStr := val.(string); isStr && (strings.Contains(lk, "token") || strings.Contains(lk, "secret") ||
					strings.Contains(lk, "password") || strings.Contains(lk, "key")) {
					delete(t, k)
					continue
				}
				walk(val)
			}
		case []any:
			for _, e := range t {
				walk(e)
			}
		}
	}
	walk(v)
	out, err := json.Marshal(v)
	if err != nil {
		return body
	}
	return out
}

// ---- help ----

// readHelpWithRoutes: the page, then the route map entries it names
func readHelpWithRoutes(topic string) (string, error) {
	text, err := ReadHelp(topic)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, r := range Routes() {
		if strings.Contains(text, r.Route) {
			lines = append(lines, fmt.Sprintf("- %s: %s. %s", r.Route, r.Page, r.What))
		}
	}
	if len(lines) > 0 {
		text += "\n\nRoutes on this page (for open_page):\n" + strings.Join(lines, "\n")
	}
	return text, nil
}

func searchHelp(query string) string {
	hits := SearchHelp(query, 8)
	var b strings.Builder
	if len(hits) == 0 {
		b.WriteString("No line matches. The topics (read one with read_help):")
		for _, t := range HelpTopics() {
			b.WriteString(fmt.Sprintf("\n- %s: %s. %s", t.Key, t.Title, t.Summary))
		}
		return b.String()
	}
	b.WriteString("Matches (topic: line); read the whole topic with read_help:")
	for _, h := range hits {
		b.WriteString(fmt.Sprintf("\n- %s (%s): %s", h.Key, h.Title, h.Line))
	}
	return b.String()
}

// ---- read_app_log ----

func (m *Manager) readLog(arg any) string {
	n := logDefault
	if f, ok := arg.(float64); ok && f >= 1 {
		n = int(f)
	}
	n = min(n, logMax)
	if m.d.LogTail == nil {
		return "The app log is not available."
	}
	lines := m.d.LogTail(n)
	if len(lines) == 0 {
		return "The app log is empty."
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = redactText(l)
	}
	return strings.Join(out, "\n")
}

// ---- open_page and draft_bug_report ----

// open_page and draft_bug_report act in the page that sent the run's last message (r.clientID), not in the page
// that sent the latest message overall: that one may be waiting for the next run.

func (m *Manager) openPage(r *run, route string) (string, error) {
	to, ok := ResolveRoute(route)
	if !ok {
		return "", fmt.Errorf("%q is not a HobStack page; use a route from the route map (read_help), with numbers in place of the placeholders", route)
	}
	m.publish("navigate", map[string]any{"route": to, "clientId": r.clientID})
	return "Opened " + to + " in the user's window.", nil
}

func (m *Manager) bugReport(r *run, title, body string, includeLog bool) string {
	m.publish("bug_report", map[string]any{"title": redactText(title), "body": redactText(body), "includeLog": includeLog,
		"clientId": r.clientID})
	return "The form is open for the user"
}
