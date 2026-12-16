package store

import (
	"database/sql"
	"encoding/json"
	"time"
)

// The debate model of brainstorming (migration 064): answers in fragments, a moderation per round,
// a verdict per decision. The card, topic and round fields live in brainstorm.go.

// BrainstormFragment is one selectable piece of an answer.
type BrainstormFragment struct {
	ID       int64  `json:"id"`
	CardID   int64  `json:"cardId"`
	Pos      int    `json:"pos"`
	Label    string `json:"label"`
	Text     string `json:"text"`
	Selected bool   `json:"selected"`
}

// ModPoint is one point of a moderation: common | single | disputed, with the agents that hold it.
type ModPoint struct {
	Text   string  `json:"text"`
	Kind   string  `json:"kind"`
	Agents []int64 `json:"agents"`
}

type ModOption struct {
	Agent int64  `json:"agent"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// ModDispute is the question the user decides (2-4 options).
type ModDispute struct {
	Question string      `json:"question"`
	Options  []ModOption `json:"options"`
}

// BrainstormModeration is the moderator's reading of a round. Status: waiting | running | done | failed.
type BrainstormModeration struct {
	ID        int64       `json:"id"`
	TopicID   int64       `json:"topicId"`
	RoundID   int64       `json:"roundId"`
	Status    string      `json:"status"`
	Headline  string      `json:"headline"`
	Points    []ModPoint  `json:"points"`  // never nil
	Dispute   *ModDispute `json:"dispute"` // nil = nothing to decide
	Prompts   []string    `json:"prompts"` // never nil
	Choice    *int        `json:"choice"`  // the option the user picked
	Stale     bool        `json:"stale"`   // an answer of the round changed after this ran
	RunID     string      `json:"runId"`
	Error     string      `json:"error"`
	CostUSD   float64     `json:"costUsd"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

// VerdictDecision: Sources are agent ids, 0 = the user.
type VerdictDecision struct {
	Text    string  `json:"text"`
	Sources []int64 `json:"sources"`
}

type VerdictExcluded struct {
	Agent int64  `json:"agent"`
	Text  string `json:"text"`
	Why   string `json:"why"`
}

type VerdictTask struct {
	Key         string `json:"key"`
	Owner       int64  `json:"owner"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Off         bool   `json:"off"`
}

// BrainstormVerdict is the written decision of a topic; its card (CardID) holds the run's status and error.
type BrainstormVerdict struct {
	ID         int64             `json:"id"`
	TopicID    int64             `json:"topicId"`
	AuthorID   int64             `json:"authorId"`
	CardID     int64             `json:"cardId"`
	Headline   string            `json:"headline"`
	Decisions  []VerdictDecision `json:"decisions"` // never nil
	Excluded   []VerdictExcluded `json:"excluded"`
	Tasks      []VerdictTask     `json:"tasks"`
	Edited     bool              `json:"edited"`
	EditedAt   *time.Time        `json:"editedAt"`
	AcceptedAt *time.Time        `json:"acceptedAt"`
	TaskIDs    []int64           `json:"taskIds"` // the tasks created at accept
	CreatedAt  time.Time         `json:"createdAt"`
}

// toJSON marshals v; a nil slice becomes [] (callers pass slices, so a nil one would be "null").
func toJSON[T any](v []T) string {
	if v == nil {
		v = []T{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// fromJSON decodes a JSON list; the result is never nil.
func fromJSON[T any](s string) []T {
	var l []T
	_ = json.Unmarshal([]byte(s), &l)
	if l == nil {
		l = []T{}
	}
	return l
}

// missing turns "no row changed" into ErrConflict when the row exists (wrong state) or ErrNotFound when it does not.
func (s *Store) missing(table string, id int64) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrConflict
	}
	return ErrNotFound
}

// ---- fragments and answers ----

// fillFragments sets Fragments (in pos order, never nil) on the given cards.
func (s *Store) fillFragments(cards []BrainstormCard) error {
	for i := range cards {
		cards[i].Fragments = []BrainstormFragment{}
		rows, err := s.db.Query(`SELECT id, card_id, pos, label, text, selected FROM brainstorm_fragments WHERE card_id = ? ORDER BY pos, id`, cards[i].ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f BrainstormFragment
			if err := rows.Scan(&f.ID, &f.CardID, &f.Pos, &f.Label, &f.Text, &f.Selected); err != nil {
				rows.Close()
				return err
			}
			cards[i].Fragments = append(cards[i].Fragments, f)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// FinishAnswer completes a running answer card with its stance, title, summary, basis and fragments
// (positions follow the given order), in one transaction. A card that is not running gives ErrConflict.
func (s *Store) FinishAnswer(cardID int64, stance, title, summary, basis string, frags []BrainstormFragment) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE brainstorm_cards SET status = 'done', kind = 'answer', stance = ?, title = ?, summary = ?, basis = ?, error = '',
		updated_at = ? WHERE id = ? AND status = 'running'`, stance, title, summary, basis, now(), cardID)
	if err := mustAffect(res, err); err != nil {
		if err == ErrNotFound {
			// the store has a single connection: release the transaction before asking again
			tx.Rollback()
			return s.missing("brainstorm_cards", cardID)
		}
		return err
	}
	for i, f := range frags {
		if _, err := tx.Exec(`INSERT INTO brainstorm_fragments (card_id, pos, label, text, selected) VALUES (?, ?, ?, ?, 0)`,
			cardID, i, f.Label, f.Text); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FinishCardData completes a reaction / sign-off / verdict card: stance, text and the JSON data.
// A card already done gives ErrConflict.
func (s *Store) FinishCardData(cardID int64, stance, text string, data json.RawMessage) error {
	res, err := s.db.Exec(`UPDATE brainstorm_cards SET status = 'done', stance = ?, text = ?, data = ?, error = '', updated_at = ?
		WHERE id = ? AND status <> 'done'`, stance, text, string(cleanData(data)), now(), cardID)
	if err := mustAffect(res, err); err != nil {
		if err == ErrNotFound {
			return s.missing("brainstorm_cards", cardID)
		}
		return err
	}
	return nil
}

// SetCardData replaces the JSON data of a card (the user accepted a sign-off's proposed task). updated_at stays:
// it is when the agent signed, compared with the verdict's edit.
func (s *Store) SetCardData(cardID int64, data json.RawMessage) error {
	return mustAffect(s.db.Exec(`UPDATE brainstorm_cards SET data = ? WHERE id = ?`, string(cleanData(data)), cardID))
}

// FragmentCard returns the card a fragment belongs to (ErrNotFound for a missing fragment).
func (s *Store) FragmentCard(id int64) (int64, error) {
	var cardID int64
	err := s.db.QueryRow(`SELECT card_id FROM brainstorm_fragments WHERE id = ?`, id).Scan(&cardID)
	return cardID, notFound(err)
}

func (s *Store) SetFragmentSelected(id int64, on bool) error {
	return mustAffect(s.db.Exec(`UPDATE brainstorm_fragments SET selected = ? WHERE id = ?`, on, id))
}

// SelectCardFragments selects (or clears) all the fragments of the card; a card with none is not an error.
func (s *Store) SelectCardFragments(cardID int64, on bool) error {
	_, err := s.db.Exec(`UPDATE brainstorm_fragments SET selected = ? WHERE card_id = ?`, on, cardID)
	return err
}

// ClearSelection unselects every fragment of the topic.
func (s *Store) ClearSelection(topicID int64) error {
	_, err := s.db.Exec(`UPDATE brainstorm_fragments SET selected = 0 WHERE selected = 1
		AND card_id IN (SELECT id FROM brainstorm_cards WHERE topic_id = ?)`, topicID)
	return err
}

// SelectedFragments returns the topic's selected fragments, by card and position. A superseded answer's
// fragments never count, even if one was ticked again.
func (s *Store) SelectedFragments(topicID int64) ([]BrainstormFragment, error) {
	rows, err := s.db.Query(`SELECT f.id, f.card_id, f.pos, f.label, f.text, f.selected FROM brainstorm_fragments f
		JOIN brainstorm_cards c ON c.id = f.card_id WHERE c.topic_id = ? AND f.selected = 1 AND c.superseded = 0 ORDER BY c.id, f.pos, f.id`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrainstormFragment{}
	for rows.Next() {
		var f BrainstormFragment
		if err := rows.Scan(&f.ID, &f.CardID, &f.Pos, &f.Label, &f.Text, &f.Selected); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// SupersedeCard marks an answer as replaced (Another answer) and unselects its fragments.
func (s *Store) SupersedeCard(oldID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := mustAffect(tx.Exec(`UPDATE brainstorm_cards SET superseded = 1, updated_at = ? WHERE id = ?`, now(), oldID)); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE brainstorm_fragments SET selected = 0 WHERE card_id = ?`, oldID); err != nil {
		return err
	}
	return tx.Commit()
}

// ---- moderations ----

const moderationCols = `id, topic_id, round_id, status, headline, points, dispute, prompts, choice, stale, run_id, error, cost_usd, created_at, updated_at`

func scanModeration(sc scanner) (BrainstormModeration, error) {
	var m BrainstormModeration
	var points, prompts, created, updated string
	var dispute sql.NullString
	var choice sql.NullInt64
	if err := sc.Scan(&m.ID, &m.TopicID, &m.RoundID, &m.Status, &m.Headline, &points, &dispute, &prompts, &choice, &m.Stale,
		&m.RunID, &m.Error, &m.CostUSD, &created, &updated); err != nil {
		return BrainstormModeration{}, notFound(err)
	}
	m.Points = fromJSON[ModPoint](points)
	for i := range m.Points {
		if m.Points[i].Agents == nil {
			m.Points[i].Agents = []int64{}
		}
	}
	m.Prompts = fromJSON[string](prompts)
	if dispute.Valid && dispute.String != "" && dispute.String != "null" {
		var d ModDispute
		if json.Unmarshal([]byte(dispute.String), &d) == nil {
			if d.Options == nil {
				d.Options = []ModOption{}
			}
			m.Dispute = &d
		}
	}
	if choice.Valid {
		c := int(choice.Int64)
		m.Choice = &c
	}
	m.CreatedAt, m.UpdatedAt = parseTime(created), parseTime(updated)
	return m, nil
}

// AddModeration creates the round's moderation, waiting.
func (s *Store) AddModeration(topicID, roundID int64) (BrainstormModeration, error) {
	ts := now()
	res, err := s.db.Exec(`INSERT INTO brainstorm_moderations (topic_id, round_id, status, created_at, updated_at) VALUES (?, ?, 'waiting', ?, ?)`,
		topicID, roundID, ts, ts)
	if err != nil {
		return BrainstormModeration{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return BrainstormModeration{}, err
	}
	return s.GetModeration(id)
}

func (s *Store) GetModeration(id int64) (BrainstormModeration, error) {
	return scanModeration(s.db.QueryRow(`SELECT `+moderationCols+` FROM brainstorm_moderations WHERE id = ?`, id))
}

// RoundModeration returns the round's moderation (the newest one); ok is false when there is none.
func (s *Store) RoundModeration(roundID int64) (BrainstormModeration, bool, error) {
	m, err := scanModeration(s.db.QueryRow(`SELECT `+moderationCols+` FROM brainstorm_moderations WHERE round_id = ? ORDER BY id DESC LIMIT 1`, roundID))
	if err == ErrNotFound {
		return BrainstormModeration{}, false, nil
	}
	return m, err == nil, err
}

// TopicModerations returns the topic's moderations, oldest first.
func (s *Store) TopicModerations(topicID int64) ([]BrainstormModeration, error) {
	rows, err := s.db.Query(`SELECT `+moderationCols+` FROM brainstorm_moderations WHERE topic_id = ? ORDER BY id`, topicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrainstormModeration{}
	for rows.Next() {
		m, err := scanModeration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetModerationState changes the state with the run and the error that go with it.
func (s *Store) SetModerationState(id int64, status, runID, errText string) error {
	return mustAffect(s.db.Exec(`UPDATE brainstorm_moderations SET status = ?, run_id = ?, error = ?, updated_at = ? WHERE id = ?`,
		status, runID, errText, now(), id))
}

// FinishModeration saves the moderator's result (headline, points, dispute, prompts, cost) and sets it done.
// The user's earlier choice and the stale flag are reset: this is a fresh reading.
func (s *Store) FinishModeration(id int64, m BrainstormModeration) error {
	var dispute any
	if m.Dispute != nil {
		if m.Dispute.Options == nil {
			m.Dispute.Options = []ModOption{}
		}
		b, _ := json.Marshal(m.Dispute)
		dispute = string(b)
	}
	return mustAffect(s.db.Exec(`UPDATE brainstorm_moderations SET status = 'done', headline = ?, points = ?, dispute = ?, prompts = ?,
		choice = NULL, stale = 0, error = '', cost_usd = ?, updated_at = ? WHERE id = ?`,
		m.Headline, toJSON(m.Points), dispute, toJSON(m.Prompts), m.CostUSD, now(), id))
}

// SetModerationChoice saves the option the user picked (nil = none).
func (s *Store) SetModerationChoice(id int64, choice *int) error {
	var c any
	if choice != nil {
		c = *choice
	}
	return mustAffect(s.db.Exec(`UPDATE brainstorm_moderations SET choice = ?, updated_at = ? WHERE id = ?`, c, now(), id))
}

// MarkModerationStale flags the round's finished moderation: an answer of the round changed after it ran.
func (s *Store) MarkModerationStale(roundID int64) error {
	_, err := s.db.Exec(`UPDATE brainstorm_moderations SET stale = 1 WHERE round_id = ? AND status = 'done'`, roundID)
	return err
}

// AddModerationCost adds the cost of a moderator run to the moderation (a retry adds to the earlier attempts).
func (s *Store) AddModerationCost(id int64, cost float64) error {
	return mustAffect(s.db.Exec(`UPDATE brainstorm_moderations SET cost_usd = cost_usd + ? WHERE id = ?`, cost, id))
}

// WaitingModerations returns the project's waiting moderations on topics that are not archived, oldest first.
func (s *Store) WaitingModerations(projectID int64) ([]BrainstormModeration, error) {
	rows, err := s.db.Query(`SELECT `+moderationCols+` FROM brainstorm_moderations WHERE status = 'waiting'
		AND topic_id IN (SELECT id FROM brainstorm_topics WHERE project_id = ? AND archived = 0) ORDER BY id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrainstormModeration{}
	for rows.Next() {
		m, err := scanModeration(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RequeueRunningModerations: at restart, running moderations go back to waiting.
func (s *Store) RequeueRunningModerations() error {
	_, err := s.db.Exec(`UPDATE brainstorm_moderations SET status = 'waiting', run_id = '', updated_at = ? WHERE status = 'running'`, now())
	return err
}

// ---- verdicts ----

const verdictCols = `id, topic_id, author_id, card_id, headline, decisions, excluded, tasks, edited, edited_at, accepted_at, task_ids, created_at`

func scanVerdict(sc scanner) (BrainstormVerdict, error) {
	var v BrainstormVerdict
	var decisions, excluded, tasks, taskIDs, created string
	var edited, accepted sql.NullString
	if err := sc.Scan(&v.ID, &v.TopicID, &v.AuthorID, &v.CardID, &v.Headline, &decisions, &excluded, &tasks, &v.Edited,
		&edited, &accepted, &taskIDs, &created); err != nil {
		return BrainstormVerdict{}, notFound(err)
	}
	v.Decisions = fromJSON[VerdictDecision](decisions)
	for i := range v.Decisions {
		if v.Decisions[i].Sources == nil {
			v.Decisions[i].Sources = []int64{}
		}
	}
	v.Excluded = fromJSON[VerdictExcluded](excluded)
	v.Tasks = fromJSON[VerdictTask](tasks)
	v.TaskIDs = fromJSON[int64](taskIDs)
	if edited.Valid {
		t := parseTime(edited.String)
		v.EditedAt = &t
	}
	if accepted.Valid {
		t := parseTime(accepted.String)
		v.AcceptedAt = &t
	}
	v.CreatedAt = parseTime(created)
	return v, nil
}

// AddVerdict saves the verdict and its card (kind verdict, VerdictID set) in one transaction.
func (s *Store) AddVerdict(v *BrainstormVerdict, card *BrainstormCard) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	ts := now()
	if card.Status == "" {
		card.Status = CardWaiting
	}
	card.Kind = CardVerdict
	card.Data = cleanData(card.Data)
	res, err := tx.Exec(`INSERT INTO brainstorm_cards (topic_id, round_id, agent_id, status, kind, title, text, data, run_id, error, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'verdict', ?, ?, ?, ?, ?, ?, ?)`,
		card.TopicID, card.RoundID, card.AgentID, card.Status, card.Title, card.Text, string(card.Data), card.RunID, card.Error, ts, ts)
	if err != nil {
		return err
	}
	if card.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	res, err = tx.Exec(`INSERT INTO brainstorm_verdicts (topic_id, author_id, card_id, headline, decisions, excluded, tasks, edited, task_ids, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		v.TopicID, v.AuthorID, card.ID, v.Headline, toJSON(v.Decisions), toJSON(v.Excluded), toJSON(v.Tasks), toJSON(v.TaskIDs), ts)
	if err != nil {
		return err
	}
	if v.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE brainstorm_cards SET verdict_id = ? WHERE id = ?`, v.ID, card.ID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	v.CardID = card.ID
	v.CreatedAt = parseTime(ts)
	card.VerdictID = &v.ID
	card.Options = nonNilStrings(card.Options)
	card.Fragments = []BrainstormFragment{}
	card.CreatedAt, card.UpdatedAt = parseTime(ts), parseTime(ts)
	return nil
}

func nonNilStrings(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func (s *Store) GetVerdict(id int64) (BrainstormVerdict, error) {
	return scanVerdict(s.db.QueryRow(`SELECT `+verdictCols+` FROM brainstorm_verdicts WHERE id = ?`, id))
}

// LatestVerdict returns the topic's newest verdict; ok is false when there is none.
func (s *Store) LatestVerdict(topicID int64) (BrainstormVerdict, bool, error) {
	v, err := scanVerdict(s.db.QueryRow(`SELECT `+verdictCols+` FROM brainstorm_verdicts WHERE topic_id = ? ORDER BY id DESC LIMIT 1`, topicID))
	if err == ErrNotFound {
		return BrainstormVerdict{}, false, nil
	}
	return v, err == nil, err
}

// SaveVerdict writes the verdict's content (headline, lists, edited and accepted marks, task ids).
// Edited with no EditedAt stamps it now.
func (s *Store) SaveVerdict(v BrainstormVerdict) error {
	var editedAt, acceptedAt any
	if v.EditedAt != nil {
		editedAt = v.EditedAt.UTC().Format(time.RFC3339Nano)
	} else if v.Edited {
		editedAt = now()
	}
	if v.AcceptedAt != nil {
		acceptedAt = v.AcceptedAt.UTC().Format(time.RFC3339Nano)
	}
	return mustAffect(s.db.Exec(`UPDATE brainstorm_verdicts SET headline = ?, decisions = ?, excluded = ?, tasks = ?, edited = ?, edited_at = ?,
		accepted_at = ?, task_ids = ? WHERE id = ?`,
		v.Headline, toJSON(v.Decisions), toJSON(v.Excluded), toJSON(v.Tasks), v.Edited, editedAt, acceptedAt, toJSON(v.TaskIDs), v.ID))
}

// SetTopicStatus sets open | decided; decided stamps decided_at, open clears it.
func (s *Store) SetTopicStatus(id int64, status string) error {
	var decided any
	if status == TopicDecided {
		decided = now()
	}
	return mustAffect(s.db.Exec(`UPDATE brainstorm_topics SET status = ?, decided_at = ? WHERE id = ?`, status, decided, id))
}
