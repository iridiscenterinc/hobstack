package store

import "time"

// AssistantMessage is one row of the global assistant's chat.
type AssistantMessage struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"` // "user" | "assistant" | "event"
	Text      string    `json:"text"`
	Page      string    `json:"page"`              // JSON of the page the user was on; user rows only
	RunID     string    `json:"runId"`             // the run that wrote it, if any
	BatchID   int64     `json:"batchId,omitempty"` // role "batch": the change card it shows
	CreatedAt time.Time `json:"createdAt"`
}

// AssistantState is the assistant's single state row.
type AssistantState struct {
	SessionID     string  `json:"sessionId"`
	SystemHash    string  `json:"systemHash"`
	ChatFrom      int64   `json:"chatFrom"`   // first visible message id; 0 = all
	SpendMonth    string  `json:"spendMonth"` // "2026-12"
	SpendMonthUSD float64 `json:"spendMonthUsd"`
	SpendTotalUSD float64 `json:"spendTotalUsd"`
	ContextTokens int64   `json:"contextTokens"` // the context at the end of the last run; 0 = unknown or a fresh session
}

// AddAssistantMessage saves a message and sets its ID and CreatedAt.
func (s *Store) AddAssistantMessage(m *AssistantMessage) error {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO assistant_messages (role, text, page, run_id, batch_id, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.Role, m.Text, m.Page, m.RunID, m.BatchID, ts)
	if err != nil {
		return err
	}
	if m.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	m.CreatedAt = parseTime(ts)
	return nil
}

// AssistantMessages returns the newest `limit` messages with id >= fromID, oldest first.
func (s *Store) AssistantMessages(fromID int64, limit int) ([]AssistantMessage, error) {
	rows, err := s.db.Query(`SELECT id, role, text, page, run_id, batch_id, created_at FROM
		(SELECT * FROM assistant_messages WHERE id >= ? ORDER BY id DESC LIMIT ?) ORDER BY id`, fromID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AssistantMessage
	for rows.Next() {
		var m AssistantMessage
		var created string
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.Page, &m.RunID, &m.BatchID, &created); err != nil {
			return nil, err
		}
		m.CreatedAt = parseTime(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

// AssistantState reads the single state row (created by the migration).
func (s *Store) AssistantState() (AssistantState, error) {
	var st AssistantState
	err := s.db.QueryRow(`SELECT session_id, system_hash, chat_from, spend_month, spend_month_usd, spend_total_usd,
		context_tokens FROM assistant_state WHERE id = 1`).
		Scan(&st.SessionID, &st.SystemHash, &st.ChatFrom, &st.SpendMonth, &st.SpendMonthUSD, &st.SpendTotalUSD,
			&st.ContextTokens)
	return st, err
}

// SetAssistantSession saves the Claude session and the hash of the system prompt it was started with.
func (s *Store) SetAssistantSession(sessionID, systemHash string) error {
	_, err := s.db.Exec(`UPDATE assistant_state SET session_id = ?, system_hash = ? WHERE id = 1`, sessionID, systemHash)
	return err
}

// SetAssistantContext saves the context size at the end of the last run (0 = a fresh session).
func (s *Store) SetAssistantContext(tokens int64) error {
	_, err := s.db.Exec(`UPDATE assistant_state SET context_tokens = ? WHERE id = 1`, tokens)
	return err
}

// AssistantNewChat drops the Claude session and hides the old messages (they stay saved):
// the visible chat starts at the next message id.
func (s *Store) AssistantNewChat() error {
	_, err := s.db.Exec(`UPDATE assistant_state SET session_id = '', system_hash = '', context_tokens = 0,
		chat_from = (SELECT COALESCE(MAX(id), 0) + 1 FROM assistant_messages) WHERE id = 1`)
	return err
}

// AddAssistantSpend adds a run's cost; the month counter restarts when the month of `at` changes.
func (s *Store) AddAssistantSpend(usd float64, at time.Time) error {
	month := at.Format("2006-01")
	_, err := s.db.Exec(`UPDATE assistant_state SET
		spend_month_usd = CASE WHEN spend_month = ? THEN spend_month_usd + ? ELSE ? END,
		spend_month = ?, spend_total_usd = spend_total_usd + ? WHERE id = 1`,
		month, usd, usd, month, usd)
	return err
}
