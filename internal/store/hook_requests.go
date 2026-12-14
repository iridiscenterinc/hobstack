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

const hookRequestCols = `id, project_id, agent_id, hook_id, hook_updated_at, name, event, matcher, from_col, to_col, col, action, text, enabled, status, created_at, decided_at`

func scanHookRequest(sc scanner) (HookRequest, error) {
	var r HookRequest
	var hookID sql.NullInt64
	var created string
	var stamp, decided sql.NullString
	h := &r.Hook
	err := sc.Scan(&r.ID, &r.ProjectID, &r.AgentID, &hookID, &stamp, &h.Name, &h.Event, &h.Matcher, &h.FromCol, &h.ToCol, &h.Column,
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
		h.UpdatedAt = parseTime(stamp.String)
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
	if r.Hook.ID == 0 {
		// the same agent asking again for a new rule with the same name replaces its open request
		if _, err := tx.Exec(`DELETE FROM hook_requests WHERE project_id = ? AND agent_id = ? AND hook_id IS NULL AND name = ? COLLATE NOCASE AND status = 'open'`,
			r.ProjectID, r.AgentID, r.Hook.Name); err != nil {
			return err
		}
	} else {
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
	res, err := tx.Exec(`INSERT INTO hook_requests (project_id, agent_id, hook_id, hook_updated_at, name, event, matcher, from_col, to_col, col, action, text, enabled, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)`,
		r.ProjectID, r.AgentID, nullID(h.ID), stampOf(h), h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, created)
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

// stampOf: the updated_at kept in a request for an existing rule (NULL for a new one)
func stampOf(h Hook) any {
	if h.ID == 0 {
		return nil
	}
	return h.UpdatedAt.UTC().Format(time.RFC3339Nano)
}

// ErrHookChanged: the rule was changed after the request was made.
var ErrHookChanged = errors.New("this hook changed after the request; decline it and ask the agent again")

// ApplyHookRequest approves a request in one transaction: it creates the rule (created_by = the agent) or updates the
// existing one, and closes the request. ErrConflict = already decided, ErrNotFound = the rule is gone (or is not of the
// request's project), ErrHookChanged = the rule changed after the request, ErrHooksFull. The caller has run CheckHook.
func (s *Store) ApplyHookRequest(id int64) (Hook, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return Hook{}, err
	}
	defer tx.Rollback()
	r, err := scanHookRequest(tx.QueryRow(`SELECT `+hookRequestCols+` FROM hook_requests WHERE id = ?`, id))
	if err != nil {
		return Hook{}, err
	}
	if r.Status != HookRequestOpen {
		return Hook{}, ErrConflict
	}
	h := r.Hook
	ts := now()
	if h.ID != 0 {
		cur, err := scanHook(tx.QueryRow(`SELECT `+hookCols+` FROM project_hooks WHERE id = ? AND project_id = ?`, h.ID, r.ProjectID))
		if err != nil {
			return Hook{}, err
		}
		if !cur.UpdatedAt.Equal(h.UpdatedAt) {
			return Hook{}, ErrHookChanged
		}
		if err := mustAffect(tx.Exec(`UPDATE project_hooks SET name = ?, event = ?, matcher = ?, from_col = ?, to_col = ?, col = ?,
			action = ?, text = ?, enabled = ?, updated_at = ? WHERE id = ?`,
			h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, ts, h.ID)); err != nil {
			return Hook{}, err
		}
		cur.Name, cur.Event, cur.Matcher, cur.FromCol, cur.ToCol, cur.Column = h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column
		cur.Action, cur.Text, cur.Enabled, cur.UpdatedAt = h.Action, h.Text, h.Enabled, parseTime(ts)
		h = cur
	} else {
		var count, last int
		if err := tx.QueryRow(`SELECT COUNT(*), COALESCE(MAX(position), 0) FROM project_hooks WHERE project_id = ?`, r.ProjectID).Scan(&count, &last); err != nil {
			return Hook{}, err
		}
		if count >= MaxHooks {
			return Hook{}, ErrHooksFull
		}
		by := r.AgentID
		h.ProjectID, h.CreatedBy, h.Position = r.ProjectID, &by, last+1
		res, err := tx.Exec(`INSERT INTO project_hooks (project_id, name, event, matcher, from_col, to_col, col, action, text, enabled, position, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			h.ProjectID, h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, h.Position, by, ts, ts)
		if err != nil {
			return Hook{}, err
		}
		if h.ID, err = res.LastInsertId(); err != nil {
			return Hook{}, err
		}
		h.CreatedAt, h.UpdatedAt = parseTime(ts), parseTime(ts)
	}
	if err := mustAffect(tx.Exec(`UPDATE hook_requests SET status = 'approved', decided_at = ? WHERE id = ?`, ts, id)); err != nil {
		return Hook{}, err
	}
	return h, tx.Commit()
}
