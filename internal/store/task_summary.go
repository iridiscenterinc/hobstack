package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// The task summary: short fields the user reads at the top of the task modal. The agents fill them through
// create_task / start_task (goal, done_when) and report_done (outcome, verified, not_done, met).
const (
	MaxGoal        = 120 // one line
	MaxOutcome     = 160 // one line
	MaxSummaryItem = 120 // each bullet of done_when / verified / not_done
	MaxSummaryList = 5   // bullets per list
)

// cleanLine trims a one-line field and checks its length; field names the argument in the error.
func cleanLine(field, v string, max int) (string, error) {
	v = strings.TrimSpace(v)
	if strings.ContainsAny(v, "\r\n") {
		return "", fmt.Errorf("%s must be one line", field)
	}
	if n := utf8.RuneCountInString(v); n > max {
		return "", fmt.Errorf("%s is %d characters; the limit is %d", field, n, max)
	}
	return v, nil
}

// cleanList trims the bullets, drops the blank ones and checks the count and each length.
func cleanList(field string, items []string) ([]string, error) {
	out := []string{}
	for _, it := range items {
		it, err := cleanLine(field+" item", it, MaxSummaryItem)
		if err != nil {
			return nil, err
		}
		if it != "" {
			out = append(out, it)
		}
	}
	if len(out) > MaxSummaryList {
		return nil, fmt.Errorf("%s has %d items; the limit is %d", field, len(out), MaxSummaryList)
	}
	return out, nil
}

// problems gathers the field errors of one call, so the agent gets all of them at once.
type problems []string

func (p *problems) add(err error) {
	if err != nil {
		*p = append(*p, err.Error())
	}
}

func (p problems) err() error {
	if len(p) == 0 {
		return nil
	}
	return errors.New(strings.Join(p, "; "))
}

// CleanBrief checks a task's goal and done_when. required = both must be given (the MCP tools);
// the user's board form passes false (no goal, done_when optional). All problems come back in one error.
func CleanBrief(goal string, doneWhen []string, required bool) (string, []string, error) {
	var p problems
	g, err := cleanLine("goal", goal, MaxGoal)
	p.add(err)
	if err == nil && required && g == "" {
		p.add(fmt.Errorf("goal is required: one line, max %d characters", MaxGoal))
	}
	items, err := cleanList("done_when", doneWhen)
	p.add(err)
	if err == nil && required && len(items) == 0 {
		p.add(fmt.Errorf("done_when is required: 1 to %d short checkable statements, max %d characters each", MaxSummaryList, MaxSummaryItem))
	}
	if err := p.err(); err != nil {
		return "", nil, err
	}
	return g, items, nil
}

// CleanReport checks report_done's summary fields; doneWhen = how many done_when items the task has
// (met holds their 1-based numbers). met comes back sorted and without duplicates. required = outcome
// must be given (the MCP tool); HobStack's own callers may report without one. All problems come back in one error.
func CleanReport(outcome string, verified, notDone []string, met []int, doneWhen int, required bool) (string, []string, []string, []int, error) {
	var p problems
	o, err := cleanLine("outcome", outcome, MaxOutcome)
	p.add(err)
	if err == nil && required && o == "" {
		p.add(fmt.Errorf("outcome is required: one line, max %d characters", MaxOutcome))
	}
	ver, err := cleanList("verified", verified)
	p.add(err)
	nd, err := cleanList("not_done", notDone)
	p.add(err)
	seen := map[int]bool{}
	m := []int{}
	for _, n := range met {
		if doneWhen == 0 {
			p.add(errors.New("met: this task has no done_when items; leave met out"))
			break
		}
		if n < 1 || n > doneWhen {
			p.add(fmt.Errorf("met: %d is not a done_when item number (1 to %d)", n, doneWhen))
			continue
		}
		if !seen[n] {
			seen[n] = true
			m = append(m, n)
		}
	}
	if err := p.err(); err != nil {
		return "", nil, nil, nil, err
	}
	sort.Ints(m)
	return o, ver, nd, m, nil
}

// summaryJSON encodes a list column; nil becomes [].
func summaryJSON[T any](v []T) string {
	if v == nil {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// decodeList reads a JSON list column; a broken or empty value gives an empty, non-nil list.
func decodeList[T any](raw string) []T {
	out := []T{}
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = []T{}
	}
	return out
}

// LastTaskRun returns the newest run on the task; ErrNotFound when it never ran.
func (s *Store) LastTaskRun(taskID int64) (Run, error) {
	var id string
	err := s.db.QueryRow(`SELECT id FROM runs WHERE task_id = ? ORDER BY started_at DESC, rowid DESC LIMIT 1`, taskID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	return s.GetRun(id)
}

// OpenWorkRequestsFromTask: the names of the projects that still owe work asked for from this task
// (work requests waiting for approval there, or approved and not yet done).
func (s *Store) OpenWorkRequestsFromTask(taskID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT p.name FROM project_requests r JOIN projects p ON p.id = r.to_project
		WHERE r.from_task = ? AND r.kind = 'work' AND r.status IN ('pending', 'approved') ORDER BY r.id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// WaitingOn: a work request a task sent to a linked project and still waits for (pending approval there, or
// approved with a task there that is not Done yet). Shown on the requesting task's card.
type WaitingOn struct {
	RequestID   int64  `json:"requestId"`
	Ref         string `json:"ref"`       // W-N
	ProjectID   int64  `json:"projectId"` // the project that owes the work
	ProjectName string `json:"projectName"`
	Status      string `json:"status"`     // ReqPending (waits for the user's approval there) / ReqApproved (being worked on)
	TaskID      *int64 `json:"taskId"`     // the task there (approved only)
	TaskRef     string `json:"taskRef"`    // its T-N there; "" while pending
	TaskStatus  string `json:"taskStatus"` // that task's status; "" while pending
	AgentName   string `json:"agentName"`  // its assignee there; "" while pending or unassigned
}

// WaitingOnByTaskID: the open work requests of one task (oldest first).
func (s *Store) WaitingOnByTaskID(taskID int64) ([]WaitingOn, error) {
	var pid int64
	if err := s.db.QueryRow(`SELECT project_id FROM tasks WHERE id = ?`, taskID).Scan(&pid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	all, err := s.WaitingOnByTask(pid)
	return all[taskID], err
}

// WaitingOnByTask: for a project, the open work requests of each of its tasks (task id -> requests, oldest first).
func (s *Store) WaitingOnByTask(projectID int64) (map[int64][]WaitingOn, error) {
	rows, err := s.db.Query(`SELECT r.from_task, r.id, r.to_project, p.name, r.status, r.to_task,
			COALESCE(t.number, 0), COALESCE(t.status, ''), COALESCE(a.name, '')
		FROM project_requests r JOIN projects p ON p.id = r.to_project
		LEFT JOIN tasks t ON t.id = r.to_task LEFT JOIN agents a ON a.id = t.assignee_id
		WHERE r.from_project = ? AND r.kind = 'work' AND r.status IN ('pending', 'approved') AND r.from_task IS NOT NULL
		ORDER BY r.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]WaitingOn{}
	for rows.Next() {
		var taskID int64
		var w WaitingOn
		var number int
		if err := rows.Scan(&taskID, &w.RequestID, &w.ProjectID, &w.ProjectName, &w.Status, &w.TaskID, &number, &w.TaskStatus, &w.AgentName); err != nil {
			return nil, err
		}
		w.Ref = ProjectRequest{ID: w.RequestID, Kind: RequestWork}.Ref()
		if w.TaskID != nil && number > 0 {
			w.TaskRef = Task{Number: number}.Ref()
		}
		out[taskID] = append(out[taskID], w)
	}
	return out, rows.Err()
}

// "How it works" (report_done how_it_works): for a task that changed code, the flow in plain words and the
// main classes / methods / functions with their file and role, so the user gets the idea without reading the code.
const (
	MaxHowFlow     = 600 // the flow: 2-5 sentences
	MaxHowParts    = 12
	MaxHowPartName = 80  // Class, Class::method, function, component
	MaxHowPartFile = 200 // path relative to the agent's folder
	MaxHowPartRole = 160 // one line
)

// HowPart is one piece of the code in the flow.
type HowPart struct {
	Name string `json:"name"`
	File string `json:"file"` // optional; relative to the folder of the agent that reported
	Role string `json:"role"`
}

// HowItWorks: the flow and the parts; nil on a task without one.
type HowItWorks struct {
	Flow  string    `json:"flow"`
	Parts []HowPart `json:"parts"`
}

// CleanHowItWorks trims and checks a how_it_works (flow required, 1 to MaxHowParts parts, each with name and
// role). The flow may span lines; the parts' fields are one line each. All problems come back in one error.
func CleanHowItWorks(h HowItWorks) (HowItWorks, error) {
	var p problems
	flow := strings.TrimSpace(h.Flow)
	switch n := utf8.RuneCountInString(flow); {
	case n == 0:
		p.add(fmt.Errorf("how_it_works.flow is required: 2-5 sentences on how the logic works end to end, max %d characters", MaxHowFlow))
	case n > MaxHowFlow:
		p.add(fmt.Errorf("how_it_works.flow is %d characters; the limit is %d", n, MaxHowFlow))
	}
	if len(h.Parts) == 0 {
		p.add(fmt.Errorf("how_it_works.parts is required: 1 to %d items {name, file, role}", MaxHowParts))
	}
	if len(h.Parts) > MaxHowParts {
		p.add(fmt.Errorf("how_it_works.parts has %d items; the limit is %d", len(h.Parts), MaxHowParts))
	}
	parts := make([]HowPart, 0, len(h.Parts))
	for i, it := range h.Parts {
		at := fmt.Sprintf("how_it_works.parts[%d]", i+1)
		name, err := cleanLine(at+".name", it.Name, MaxHowPartName)
		p.add(err)
		if err == nil && name == "" {
			p.add(fmt.Errorf("%s.name is required (a class, method, function or component)", at))
		}
		file, err := cleanLine(at+".file", it.File, MaxHowPartFile)
		p.add(err)
		role, err := cleanLine(at+".role", it.Role, MaxHowPartRole)
		p.add(err)
		if err == nil && role == "" {
			p.add(fmt.Errorf("%s.role is required (what it does in the flow, one line)", at))
		}
		parts = append(parts, HowPart{Name: name, File: file, Role: role})
	}
	if err := p.err(); err != nil {
		return HowItWorks{}, err
	}
	return HowItWorks{Flow: flow, Parts: parts}, nil
}

// howColumns encodes a task's how_it_works for the how_flow / how_parts columns ("", "" = none).
func howColumns(h *HowItWorks) (string, string) {
	if h == nil {
		return "", ""
	}
	b, _ := json.Marshal(h.Parts)
	return h.Flow, string(b)
}

// decodeHow reads the columns back; nil when the task has neither a flow nor parts.
func decodeHow(flow, parts string) *HowItWorks {
	list := decodeList[HowPart](parts)
	if strings.TrimSpace(flow) == "" && len(list) == 0 {
		return nil
	}
	return &HowItWorks{Flow: flow, Parts: list}
}
