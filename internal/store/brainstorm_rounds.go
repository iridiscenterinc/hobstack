package store

import (
	"cmp"
	"slices"
)

// Round bookkeeping for the debate: when a round is over, and the order agents speak in.

// terminalCardSQL lists the card states a run can no longer change by itself.
const terminalCardSQL = `('done', 'failed', 'stopped', 'skipped')`

// RoundComplete says whether every card of the round has ended (done, failed, stopped or skipped).
// Verdict and sign-off cards and superseded answers do not count; a round with no card is not complete.
func (s *Store) RoundComplete(roundID int64) (bool, error) {
	var total, open int
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status IN `+terminalCardSQL+` THEN 0 ELSE 1 END), 0)
		FROM brainstorm_cards WHERE round_id = ? AND verdict_id IS NULL AND kind NOT IN ('verdict', 'signoff') AND superseded = 0`,
		roundID).Scan(&total, &open)
	if err != nil {
		return false, err
	}
	return total > 0 && open == 0, nil
}

// TeamOrder returns the agents in team order: roots first, then by depth in the hierarchy, then by id.
// The depth counts only the ancestors among the given agents (a lead outside the list is not counted).
// The input is not changed.
func TeamOrder(agents []Agent) []Agent {
	byID := make(map[int64]Agent, len(agents))
	for _, a := range agents {
		byID[a.ID] = a
	}
	depth := make(map[int64]int, len(agents))
	for _, a := range agents {
		d := 0
		seen := map[int64]bool{a.ID: true} // guards against a broken (cyclic) hierarchy
		for p := a.ParentID; p != nil; {
			lead, ok := byID[*p]
			if !ok || seen[lead.ID] {
				break
			}
			seen[lead.ID] = true
			d++
			p = lead.ParentID
		}
		depth[a.ID] = d
	}
	out := slices.Clone(agents)
	slices.SortStableFunc(out, func(x, y Agent) int {
		if c := cmp.Compare(depth[x.ID], depth[y.ID]); c != 0 {
			return c
		}
		return cmp.Compare(x.ID, y.ID)
	})
	return out
}
