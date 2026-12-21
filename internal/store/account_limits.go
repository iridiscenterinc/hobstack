package store

import (
	"database/sql"
	"time"
)

// AccountLimit: a Claude account used up until Until (0 = Default).
type AccountLimit struct {
	AccountID int64     `json:"accountId"`
	Until     time.Time `json:"until"`
}

// SetAccountLimit records that the account hit its usage limit until the given time (the row is created when the
// account has no usage yet). A later limit time never moves back: two runs may report the same limit.
func (s *Store) SetAccountLimit(accountID int64, until time.Time) error {
	at := until.UTC().Format(time.RFC3339Nano)
	_, err := s.db.Exec(`INSERT INTO account_usage (account_id, status, five_hour_used, seven_day_used, updated_at, limited_until)
		VALUES (?, 'rejected', 0, 0, ?, ?)
		ON CONFLICT(account_id) DO UPDATE SET limited_until = CASE
			WHEN account_usage.limited_until > excluded.limited_until THEN account_usage.limited_until
			ELSE excluded.limited_until END`, accountID, now(), at)
	return err
}

// ClearAccountLimit: the account works again.
func (s *Store) ClearAccountLimit(accountID int64) error {
	_, err := s.db.Exec(`UPDATE account_usage SET limited_until = '' WHERE account_id = ?`, accountID)
	return err
}

// AccountLimits: the accounts that are used up at `at` (the time not passed yet), by account id.
func (s *Store) AccountLimits(at time.Time) (map[int64]time.Time, error) {
	rows, err := s.db.Query(`SELECT account_id, limited_until FROM account_usage WHERE limited_until != ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var until string
		if err := rows.Scan(&id, &until); err != nil {
			return nil, err
		}
		if t := parseTime(until); t.After(at) {
			out[id] = t
		}
	}
	return out, rows.Err()
}

// PauseForLimit pauses the project because its account hit the usage limit; it starts again by itself
// once the account resets (the team's minute check). The reason shows on the board.
func (s *Store) PauseForLimit(id int64, reason string) error {
	return mustAffect(s.db.Exec(`UPDATE projects SET paused = 1, pause_reason = ?, limit_wait = 1 WHERE id = ?`, reason, id))
}

// LimitWaits: the projects paused by a usage limit and still paused.
func (s *Store) LimitWaits() ([]int64, error) {
	return s.ids(`SELECT id FROM projects WHERE limit_wait = 1 AND paused = 1`)
}

// HomeAccounts: the projects moved to another account while theirs was used up -> the account to go back to.
func (s *Store) HomeAccounts() (map[int64]int64, error) {
	rows, err := s.db.Query(`SELECT id, home_account FROM projects WHERE home_account IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, home int64
		if err := rows.Scan(&id, &home); err != nil {
			return nil, err
		}
		out[id] = home
	}
	return out, rows.Err()
}

// SetHomeAccount: the account the project goes back to when it resets (nil = none: the project stays where it is).
func (s *Store) SetHomeAccount(id int64, home *int64) error {
	return mustAffect(s.db.Exec(`UPDATE projects SET home_account = ? WHERE id = ?`, nullPtr(home), id))
}

// HomeAccount: the project's account to go back to; ok false = not moved.
func (s *Store) HomeAccount(id int64) (int64, bool, error) {
	var home sql.NullInt64
	if err := s.db.QueryRow(`SELECT home_account FROM projects WHERE id = ?`, id).Scan(&home); err != nil {
		return 0, false, notFound(err)
	}
	return home.Int64, home.Valid, nil
}

func (s *Store) ids(query string, args ...any) ([]int64, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
