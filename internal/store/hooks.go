package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Project hooks: rules per project that run a command or add an instruction when an event happens.
// Group A events are Claude Code's own hook events (they go into --settings); group B are HobStack's
// board events. This file is only storage and validation.

// The two things a rule can do.
const (
	HookActionCommand     = "command"
	HookActionInstruction = "instruction"
)

// Group A: Claude Code events.
const (
	HookPreToolUse       = "PreToolUse"
	HookPostToolUse      = "PostToolUse"
	HookStop             = "Stop"
	HookSessionStart     = "SessionStart"
	HookUserPromptSubmit = "UserPromptSubmit"
	HookPreCompact       = "PreCompact" // command only
)

// Group B: HobStack events.
const (
	HookTaskCreated   = "task_created"
	HookReportSent    = "report_sent"
	HookSentBack      = "sent_back"
	HookNeedsYou      = "needs_you"
	HookRunFailed     = "run_failed"
	HookBeforeMove    = "before_move"
	HookEnteredColumn = "entered_column"
)

// Limits.
const (
	MaxHooks      = 50
	MaxHookText   = 4000
	MaxHookName   = 60
	MaxHookOutput = 256 << 10 // a run keeps the last 256 KB of output
)

// ErrHooksFull: the project already has MaxHooks rules.
var ErrHooksFull = errors.New("a project can have at most 50 hooks")

var claudeHookEvents = []string{HookPreToolUse, HookPostToolUse, HookStop, HookSessionStart, HookUserPromptSubmit, HookPreCompact}
var boardHookEvents = []string{HookTaskCreated, HookReportSent, HookSentBack, HookNeedsYou, HookRunFailed, HookBeforeMove, HookEnteredColumn}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// IsClaudeHookEvent: the event is one of Claude Code's (group A).
func IsClaudeHookEvent(event string) bool { return inList(claudeHookEvents, event) }

// Hook is one rule of a project.
type Hook struct {
	ID        int64     `json:"id"`
	ProjectID int64     `json:"projectId"`
	Name      string    `json:"name"`
	Event     string    `json:"event"`
	Matcher   string    `json:"matcher"` // PreToolUse / PostToolUse only: the tool name pattern
	FromCol   string    `json:"from"`    // before_move only; "" = any column
	ToCol     string    `json:"to"`      // before_move only; "" = any column
	Column    string    `json:"column"`  // entered_column only (required)
	Action    string    `json:"action"`  // HookActionCommand or HookActionInstruction
	Text      string    `json:"text"`    // the command, or the instruction
	Enabled   bool      `json:"enabled"`
	Position  int       `json:"position"`
	CreatedBy *int64    `json:"createdBy"` // the agent that made the rule through its MCP tools; nil = the user
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// checkColumnKey: a board column key ("" = any column when allowEmpty).
func checkColumnKey(key string, allowEmpty bool, stages []Stage) bool {
	switch key {
	case "":
		return allowEmpty
	case "queued", "in_progress", "review", "done":
		return true
	}
	for _, st := range stages {
		if key == fmt.Sprintf("stage:%d", st.ID) {
			return true
		}
	}
	return false
}

// CheckHook validates a rule and returns one error that lists every problem.
// stages are the project's current stages (a column key "stage:<id>" must name one of them).
func CheckHook(h Hook, stages []Stage) error {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }

	if n := utf8.RuneCountInString(strings.TrimSpace(h.Name)); n < 1 || n > MaxHookName {
		add("name must be 1 to %d characters", MaxHookName)
	}
	if !IsClaudeHookEvent(h.Event) && !inList(boardHookEvents, h.Event) {
		add("event %q is not known", h.Event)
	}
	if h.Action != HookActionCommand && h.Action != HookActionInstruction {
		add("action must be %q or %q", HookActionCommand, HookActionInstruction)
	}
	if h.Action == HookActionInstruction && h.Event == HookPreCompact {
		add("an instruction cannot run on PreCompact (only a command)")
	}
	if n := utf8.RuneCountInString(strings.TrimSpace(h.Text)); n < 1 || n > MaxHookText {
		add("text must be 1 to %d characters", MaxHookText)
	}
	if h.Matcher != "" && h.Event != HookPreToolUse && h.Event != HookPostToolUse {
		add("matcher is only for PreToolUse and PostToolUse")
	}
	if h.Event != HookBeforeMove {
		if h.FromCol != "" {
			add("from is only for before_move")
		}
		if h.ToCol != "" {
			add("to is only for before_move")
		}
	} else {
		if !checkColumnKey(h.FromCol, true, stages) {
			add("from %q is not a column of this project", h.FromCol)
		}
		if !checkColumnKey(h.ToCol, true, stages) {
			add("to %q is not a column of this project", h.ToCol)
		}
	}
	if h.Event == HookEnteredColumn {
		if h.Column == "" {
			add("column is required for entered_column")
		} else if !checkColumnKey(h.Column, false, stages) {
			add("column %q is not a column of this project", h.Column)
		}
	} else if h.Column != "" {
		add("column is only for entered_column")
	}
	if len(problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(problems, "; "))
}

const hookCols = `id, project_id, name, event, matcher, from_col, to_col, col, action, text, enabled, position, created_by, created_at, updated_at`

func scanHook(sc scanner) (Hook, error) {
	var h Hook
	var created, updated string
	var by sql.NullInt64
	err := sc.Scan(&h.ID, &h.ProjectID, &h.Name, &h.Event, &h.Matcher, &h.FromCol, &h.ToCol, &h.Column,
		&h.Action, &h.Text, &h.Enabled, &h.Position, &by, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Hook{}, ErrNotFound
	}
	if err != nil {
		return Hook{}, err
	}
	if by.Valid {
		h.CreatedBy = &by.Int64
	}
	h.CreatedAt, h.UpdatedAt = parseTime(created), parseTime(updated)
	return h, nil
}

// ListHooks returns the project's rules in their order.
func (s *Store) ListHooks(projectID int64) ([]Hook, error) {
	rows, err := s.db.Query(`SELECT `+hookCols+` FROM project_hooks WHERE project_id = ? ORDER BY position, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Hook
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// GetHook returns one rule (ErrNotFound if it does not exist).
func (s *Store) GetHook(id int64) (Hook, error) {
	return scanHook(s.db.QueryRow(`SELECT `+hookCols+` FROM project_hooks WHERE id = ?`, id))
}

// ClaudeHookEvents / BoardHookEvents: the known events, for the MCP tools' schema and messages.
func ClaudeHookEvents() []string { return append([]string(nil), claudeHookEvents...) }
func BoardHookEvents() []string  { return append([]string(nil), boardHookEvents...) }

// CreateHook adds a rule at the end of the project's list. The caller has run CheckHook.
func (s *Store) CreateHook(h *Hook) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count, last int
	if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(position), 0) FROM project_hooks WHERE project_id = ?`, h.ProjectID).Scan(&count, &last); err != nil {
		return err
	}
	if count >= MaxHooks {
		return ErrHooksFull
	}
	ts := now()
	h.Position = last + 1
	res, err := tx.Exec(`INSERT INTO project_hooks (project_id, name, event, matcher, from_col, to_col, col, action, text, enabled, position, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.ProjectID, h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, h.Position, h.CreatedBy, ts, ts)
	if err != nil {
		return err
	}
	if h.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	h.CreatedAt, h.UpdatedAt = parseTime(ts), parseTime(ts)
	return tx.Commit()
}

// UpdateHook saves the rule's fields (not its project or position).
func (s *Store) UpdateHook(h *Hook) error {
	ts := now()
	err := mustAffect(s.db.Exec(`UPDATE project_hooks SET name = ?, event = ?, matcher = ?, from_col = ?, to_col = ?, col = ?,
		action = ?, text = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, ts, h.ID))
	if err != nil {
		return err
	}
	h.UpdatedAt = parseTime(ts)
	return nil
}

// DeleteHook removes a rule (its past runs stay as history).
func (s *Store) DeleteHook(id int64) error {
	return mustAffect(s.db.Exec(`DELETE FROM project_hooks WHERE id = ?`, id))
}

// ReorderHooks gives the rules the positions of ids (in that order). ids must be exactly the project's rules.
func (s *Store) ReorderHooks(projectID int64, ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM project_hooks WHERE project_id = ?`, projectID).Scan(&count); err != nil {
		return err
	}
	if count != len(ids) {
		return errors.New("the order must list every hook of the project")
	}
	for i, id := range ids {
		if err := mustAffect(tx.Exec(`UPDATE project_hooks SET position = ? WHERE id = ? AND project_id = ?`, i+1, id, projectID)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Statuses of a hook run.
const (
	HookStatusWaiting     = "waiting"
	HookStatusRunning     = "running"
	HookStatusDone        = "done"
	HookStatusFailed      = "failed"
	HookStatusStopped     = "stopped"
	HookStatusInterrupted = "interrupted"
)

// HookRun is one execution of a command rule on a task.
type HookRun struct {
	ID        int64      `json:"id"`
	ProjectID int64      `json:"projectId"`
	TaskID    int64      `json:"taskId"`
	HookID    int64      `json:"hookId"`
	HookName  string     `json:"hookName"`
	Event     string     `json:"event"`
	FromCol   string     `json:"from"`
	ToCol     string     `json:"to"`
	Status    string     `json:"status"`
	ExitCode  *int       `json:"exitCode"`
	Output    string     `json:"output"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"`
}

const hookRunCols = `id, project_id, task_id, hook_id, hook_name, event, from_col, to_col, status, exit_code, output, started_at, ended_at`

func scanHookRun(sc scanner) (HookRun, error) {
	var r HookRun
	var exit sql.NullInt64
	var started string
	var ended sql.NullString
	if err := sc.Scan(&r.ID, &r.ProjectID, &r.TaskID, &r.HookID, &r.HookName, &r.Event, &r.FromCol, &r.ToCol,
		&r.Status, &exit, &r.Output, &started, &ended); err != nil {
		return HookRun{}, err
	}
	r.StartedAt = parseTime(started)
	if exit.Valid {
		c := int(exit.Int64)
		r.ExitCode = &c
	}
	if ended.Valid {
		at := parseTime(ended.String)
		r.EndedAt = &at
	}
	return r, nil
}

// CreateHookRun records a run (usually Status "waiting"); StartedAt is set to now.
func (s *Store) CreateHookRun(r *HookRun) error {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO hook_runs (project_id, task_id, hook_id, hook_name, event, from_col, to_col, status, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ProjectID, r.TaskID, r.HookID, r.HookName, r.Event, r.FromCol, r.ToCol, r.Status, ts)
	if err != nil {
		return err
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	r.StartedAt = parseTime(ts)
	return nil
}

// SetHookRunRunning marks a waiting run as running and restarts its clock.
func (s *Store) SetHookRunRunning(id int64) error {
	return mustAffect(s.db.Exec(`UPDATE hook_runs SET status = ?, started_at = ? WHERE id = ?`, HookStatusRunning, now(), id))
}

// FinishHookRun closes a run with its status, exit code (nil = none) and output (only the last MaxHookOutput bytes are kept).
func (s *Store) FinishHookRun(id int64, status string, exit *int, output string) error {
	if len(output) > MaxHookOutput {
		output = output[len(output)-MaxHookOutput:]
		// the cut may fall inside a multi-byte character: drop its leftover bytes
		for len(output) > 0 && !utf8.RuneStart(output[0]) {
			output = output[1:]
		}
	}
	var code any
	if exit != nil {
		code = *exit
	}
	return mustAffect(s.db.Exec(`UPDATE hook_runs SET status = ?, exit_code = ?, output = ?, ended_at = ? WHERE id = ?`,
		status, code, output, now(), id))
}

// ListHookRuns returns the runs of a task, newest first.
func (s *Store) ListHookRuns(taskID int64) ([]HookRun, error) {
	rows, err := s.db.Query(`SELECT `+hookRunCols+` FROM hook_runs WHERE task_id = ? ORDER BY id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HookRun
	for rows.Next() {
		r, err := scanHookRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InterruptHookRuns marks the waiting and running runs as interrupted (at startup, nothing is running) and returns them.
func (s *Store) InterruptHookRuns() ([]HookRun, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT ` + hookRunCols + ` FROM hook_runs WHERE status IN ('waiting', 'running') ORDER BY id`)
	if err != nil {
		return nil, err
	}
	var out []HookRun
	for rows.Next() {
		r, err := scanHookRun(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		r.Status = HookStatusInterrupted
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE hook_runs SET status = ?, ended_at = ? WHERE status IN ('waiting', 'running')`, HookStatusInterrupted, now()); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// SetTaskHookFailed records the name of the rule whose command failed on the task ("" clears it).
// It does not touch updated_at: it is not a state change of the task.
func (s *Store) SetTaskHookFailed(taskID int64, name string) error {
	return mustAffect(s.db.Exec(`UPDATE tasks SET hook_failed = ? WHERE id = ?`, name, taskID))
}

// BoardColumn is the key of the board column a task sits in: queued, in_progress, review, done or
// stage:<id>; "" for an archived task. Same rule as colKey in workspace.js: a task in a stage (that still
// exists) sits in the stage's column unless it waits for review or is done; blocked sits in Review.
func BoardColumn(t Task, stages []Stage) string {
	if t.Status == StatusArchived {
		return ""
	}
	if t.StageID != nil && t.Status != StatusReview && t.Status != StatusDone {
		for _, st := range stages {
			if st.ID == *t.StageID {
				return fmt.Sprintf("stage:%d", st.ID)
			}
		}
	}
	switch t.Status {
	case StatusInProgress:
		return "in_progress"
	case StatusReview, StatusBlocked:
		return "review"
	case StatusDone:
		return "done"
	}
	return "queued"
}

// ColumnLabel is the column's name as the board shows it ("" if a stage no longer exists).
func ColumnLabel(key string, stages []Stage) string {
	switch key {
	case "queued":
		return "Queued"
	case "in_progress":
		return "In progress"
	case "review":
		return "Review"
	case "done":
		return "Done"
	}
	for _, st := range stages {
		if key == fmt.Sprintf("stage:%d", st.ID) {
			return st.Name
		}
	}
	return ""
}
