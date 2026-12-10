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

// CleanBrief checks a task's goal and done_when. required = both must be given (the MCP tools);
// the user's board form passes false (no goal, done_when optional).
func CleanBrief(goal string, doneWhen []string, required bool) (string, []string, error) {
	g, err := cleanLine("goal", goal, MaxGoal)
	if err != nil {
		return "", nil, err
	}
	items, err := cleanList("done_when", doneWhen)
	if err != nil {
		return "", nil, err
	}
	if required && g == "" {
		return "", nil, fmt.Errorf("goal is required: one line, max %d characters", MaxGoal)
	}
	if required && len(items) == 0 {
		return "", nil, fmt.Errorf("done_when is required: 1 to %d short checkable statements, max %d characters each", MaxSummaryList, MaxSummaryItem)
	}
	return g, items, nil
}

// CleanReport checks report_done's summary fields; doneWhen = how many done_when items the task has
// (met holds their 1-based numbers). met comes back sorted and without duplicates. required = outcome
// must be given (the MCP tool); HobStack's own callers may report without one.
func CleanReport(outcome string, verified, notDone []string, met []int, doneWhen int, required bool) (string, []string, []string, []int, error) {
	o, err := cleanLine("outcome", outcome, MaxOutcome)
	if err != nil {
		return "", nil, nil, nil, err
	}
	if required && o == "" {
		return "", nil, nil, nil, fmt.Errorf("outcome is required: one line, max %d characters", MaxOutcome)
	}
	ver, err := cleanList("verified", verified)
	if err != nil {
		return "", nil, nil, nil, err
	}
	nd, err := cleanList("not_done", notDone)
	if err != nil {
		return "", nil, nil, nil, err
	}
	seen := map[int]bool{}
	m := []int{}
	for _, n := range met {
		if doneWhen == 0 {
			return "", nil, nil, nil, errors.New("met: this task has no done_when items; leave met out")
		}
		if n < 1 || n > doneWhen {
			return "", nil, nil, nil, fmt.Errorf("met: %d is not a done_when item number (1 to %d)", n, doneWhen)
		}
		if !seen[n] {
			seen[n] = true
			m = append(m, n)
		}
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
