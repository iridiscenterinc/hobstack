package store

import (
	"database/sql"
	"errors"
	"time"
)

// AssistantBatch is one change of the assistant (a tool call): its card in the chat, Proposed or applied.
// Ops and Changes are JSON kept as text: the assistant package owns their shape.
type AssistantBatch struct {
	ID        int64      `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	Status    string     `json:"status"` // proposed | applied | dropped | undone | failed
	Tool      string     `json:"tool"`
	ProjectID int64      `json:"projectId"` // 0 = none (or the project was deleted)
	Title     string     `json:"title"`
	Ops       string     `json:"-"`
	Changes   string     `json:"-"`
	Note      string     `json:"note"`  // e.g. "Always asks you: it turns on Full autonomy"
	Error     string     `json:"error"` // why Apply / Undo failed
	DecidedAt *time.Time `json:"decidedAt"`
}

// Batch statuses.
const (
	BatchProposed = "proposed"
	BatchApplied  = "applied"
	BatchDropped  = "dropped"
	BatchUndone   = "undone"
	BatchFailed   = "failed"
)

const batchCols = `id, created_at, status, tool, project_id, title, ops, changes, note, error, decided_at`

func scanBatch(sc scanner) (AssistantBatch, error) {
	var b AssistantBatch
	var created string
	var project sql.NullInt64
	var decided sql.NullString
	if err := sc.Scan(&b.ID, &created, &b.Status, &b.Tool, &project, &b.Title, &b.Ops, &b.Changes, &b.Note, &b.Error, &decided); err != nil {
		return b, err
	}
	b.CreatedAt = parseTime(created)
	b.ProjectID = project.Int64
	if decided.Valid {
		t := parseTime(decided.String)
		b.DecidedAt = &t
	}
	return b, nil
}

// AddAssistantBatch saves a new batch and sets its ID and CreatedAt.
func (s *Store) AddAssistantBatch(b *AssistantBatch) error {
	ts := now()
	var project any
	if b.ProjectID != 0 {
		project = b.ProjectID
	}
	res, err := s.db.Exec(`INSERT INTO assistant_batches (created_at, status, tool, project_id, title, ops, changes, note, error)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, ts, b.Status, b.Tool, project, b.Title, b.Ops, b.Changes, b.Note, b.Error)
	if err != nil {
		return err
	}
	if b.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	b.CreatedAt = parseTime(ts)
	return nil
}

// GetAssistantBatch reads one batch; ErrNotFound when missing.
func (s *Store) GetAssistantBatch(id int64) (AssistantBatch, error) {
	b, err := scanBatch(s.db.QueryRow(`SELECT `+batchCols+` FROM assistant_batches WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	return b, err
}

// AssistantBatches reads the batches with these ids (missing ones are skipped).
func (s *Store) AssistantBatches(ids []int64) ([]AssistantBatch, error) {
	var out []AssistantBatch
	for _, id := range ids {
		b, err := s.GetAssistantBatch(id)
		if errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// SaveAssistantBatch writes the batch's status, ops, changes, note and error, only if its status is still `from`
// (so two clicks cannot both apply it); false = it had already moved on. decided stamps decided_at.
func (s *Store) SaveAssistantBatch(b AssistantBatch, from string, decided bool) (bool, error) {
	var at any
	if decided {
		at = now()
	}
	res, err := s.db.Exec(`UPDATE assistant_batches SET status = ?, ops = ?, changes = ?, note = ?, error = ?,
		decided_at = COALESCE(?, decided_at) WHERE id = ? AND status = ?`, b.Status, b.Ops, b.Changes, b.Note, b.Error, at, b.ID, from)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
