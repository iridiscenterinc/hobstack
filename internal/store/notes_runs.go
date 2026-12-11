package store

import (
	"database/sql"
	"errors"
	"time"
)

// NotesRun is the state of the last "map the code into memory" run of a project.
type NotesRun struct {
	RanAt     *time.Time `json:"ranAt"` // nil = never ran
	Model     string     `json:"model"`
	CostUSD   float64    `json:"costUsd"`
	Added     int        `json:"added"`
	Updated   int        `json:"updated"`
	Forgotten int        `json:"forgotten"`
	LastError string     `json:"lastError"`
}

// GetNotesRun returns the last init run (the zero value if there was none).
func (s *Store) GetNotesRun(projectID int64) (NotesRun, error) {
	var r NotesRun
	var ran sql.NullString
	err := s.db.QueryRow(`SELECT ran_at, model, cost_usd, added, updated, forgotten, last_error
		FROM project_memory_runs WHERE project_id = ?`, projectID).
		Scan(&ran, &r.Model, &r.CostUSD, &r.Added, &r.Updated, &r.Forgotten, &r.LastError)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if ran.Valid {
		t := parseTime(ran.String)
		r.RanAt = &t
	}
	return r, err
}

// RecordNotesRun saves the end of an init run (the time is now; the row is replaced).
func (s *Store) RecordNotesRun(projectID int64, r NotesRun) error {
	_, err := s.db.Exec(`INSERT INTO project_memory_runs (project_id, ran_at, model, cost_usd, added, updated, forgotten, last_error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET ran_at = excluded.ran_at, model = excluded.model, cost_usd = excluded.cost_usd,
			added = excluded.added, updated = excluded.updated, forgotten = excluded.forgotten, last_error = excluded.last_error`,
		projectID, now(), r.Model, r.CostUSD, r.Added, r.Updated, r.Forgotten, r.LastError)
	return err
}
