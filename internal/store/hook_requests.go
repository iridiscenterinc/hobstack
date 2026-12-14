package store

import (
	"database/sql"
	"errors"
	"time"
)

// The states of a hook request.
const (
	HookRequestOpen     = "open"
	HookRequestApproved = "approved"
	HookRequestDeclined = "declined"
)

// MaxOpenHookRequests: how many hook requests can wait at once in a project.
const MaxOpenHookRequests = 5

// HookRequest: an agent proposes a command hook (a new one, or a change that makes a rule run a new command);
// only the user approves it (Needs you). Hook holds the rule as it becomes on approval (ID = the target rule, 0 = new).
type HookRequest struct {
	ID        int64      `json:"id"`
	ProjectID int64      `json:"projectId"`
	AgentID   int64      `json:"agentId"`
	Hook      Hook       `json:"hook"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"createdAt"`
	DecidedAt *time.Time `json:"decidedAt"`
}

const hookRequestCols = `id, project_id, agent_id, hook_id, name, event, matcher, from_col, to_col, col, action, text, enabled, status, created_at, decided_at`

func scanHookRequest(sc scanner) (HookRequest, error) {
	var r HookRequest
	var hookID sql.NullInt64
	var created string
	var decided sql.NullString
	h := &r.Hook
	err := sc.Scan(&r.ID, &r.ProjectID, &r.AgentID, &hookID, &h.Name, &h.Event, &h.Matcher, &h.FromCol, &h.ToCol, &h.Column,
		&h.Action, &h.Text, &h.Enabled, &r.Status, &created, &decided)
	if errors.Is(err, sql.ErrNoRows) {
		return HookRequest{}, ErrNotFound
	}
	if err != nil {
		return HookRequest{}, err
	}
	h.ProjectID = r.ProjectID
	if hookID.Valid {
		h.ID = hookID.Int64
	}
	r.CreatedAt = parseTime(created)
	if decided.Valid {
		t := parseTime(decided.String)
		r.DecidedAt = &t
	}
	return r, nil
}

// AddHookRequest saves an open request. A request for an existing rule (Hook.ID != 0) replaces the agent's
// open one for that rule. ErrHookRequestsFull when the project already has MaxOpenHookRequests others.
func (s *Store) AddHookRequest(r *HookRequest) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if r.Hook.ID != 0 {
		if _, err := tx.Exec(`DELETE FROM hook_requests WHERE project_id = ? AND agent_id = ? AND hook_id = ? AND status = 'open'`,
			r.ProjectID, r.AgentID, r.Hook.ID); err != nil {
			return err
		}
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM hook_requests WHERE project_id = ? AND status = 'open'`, r.ProjectID).Scan(&n); err != nil {
		return err
	}
	if n >= MaxOpenHookRequests {
		return ErrHookRequestsFull
	}
	created := now()
	h := r.Hook
	res, err := tx.Exec(`INSERT INTO hook_requests (project_id, agent_id, hook_id, name, event, matcher, from_col, to_col, col, action, text, enabled, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)`,
		r.ProjectID, r.AgentID, nullID(h.ID), h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, created)
	if err != nil {
		return err
	}
	if r.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	r.Status, r.CreatedAt = HookRequestOpen, parseTime(created)
	return nil
}

// ErrHookRequestsFull: the project already has MaxOpenHookRequests open hook requests.
var ErrHookRequestsFull = errors.New("5 hook requests already wait for the user in this project; wait for their decision")

func (s *Store) GetHookRequest(id int64) (HookRequest, error) {
	return scanHookRequest(s.db.QueryRow(`SELECT `+hookRequestCols+` FROM hook_requests WHERE id = ?`, id))
}

// ListOpenHookRequests: the project's open requests, oldest first (never nil).
func (s *Store) ListOpenHookRequests(projectID int64) ([]HookRequest, error) {
	rows, err := s.db.Query(`SELECT `+hookRequestCols+` FROM hook_requests WHERE project_id = ? AND status = 'open' ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HookRequest{}
	for rows.Next() {
		r, err := scanHookRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CountOpenHookRequests(projectID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM hook_requests WHERE project_id = ? AND status = 'open'`, projectID).Scan(&n)
	return n, err
}

// CloseHookRequest closes an open request (approved / declined); ErrConflict if it was already closed.
func (s *Store) CloseHookRequest(id int64, status string) error {
	res, err := s.db.Exec(`UPDATE hook_requests SET status = ?, decided_at = ? WHERE id = ? AND status = 'open'`, status, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetHookRequest(id); err != nil {
			return err
		}
		return ErrConflict
	}
	return nil
}
