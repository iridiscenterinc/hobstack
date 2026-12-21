package web

import (
	"encoding/json"
	"net/http"
	"time"

	"hobstack/internal/store"
)

// usageView: the project's Claude account while a usage limit matters (team/account_limit.go): the account is used
// up now, or the project moved off its own used-up account and goes back at the reset. nil otherwise.
type usageView struct {
	AccountID   int64           `json:"accountId"` // the project's account now; 0 = Default
	AccountName string          `json:"accountName"`
	Until       *time.Time      `json:"until,omitempty"` // the project's account is used up until then
	Waiting     bool            `json:"waiting"`         // the team is paused by the limit (a Needs you item)
	Home        *accountChoice  `json:"home,omitempty"`  // the account it goes back to, with its reset
	SwitchTo    []accountChoice `json:"switchTo"`        // the other accounts; Until = used up too
}

type accountChoice struct {
	ID    int64      `json:"id"`
	Name  string     `json:"name"`
	Until *time.Time `json:"until,omitempty"`
}

// usageOf: nil when no limit touches the project. limits = store.AccountLimits(now), read once per request.
func (s *Server) usageOf(p store.Project, limits map[int64]time.Time, accounts []store.Account) *usageView {
	cur := int64(0)
	if p.AccountID != nil {
		cur = *p.AccountID
	}
	until, used := limits[cur]
	if !used && p.HomeAccount == nil && !p.LimitWait {
		return nil
	}
	names := map[int64]string{0: store.DefaultAccountName}
	all := []int64{0}
	for _, a := range accounts {
		names[a.ID] = a.Name
		all = append(all, a.ID)
	}
	choice := func(id int64) accountChoice {
		c := accountChoice{ID: id, Name: names[id]}
		if u, ok := limits[id]; ok {
			c.Until = &u
		}
		return c
	}
	u := &usageView{AccountID: cur, AccountName: names[cur], Waiting: p.Paused && p.LimitWait, SwitchTo: []accountChoice{}}
	if used {
		u.Until = &until
	}
	if p.HomeAccount != nil {
		h := choice(*p.HomeAccount)
		u.Home = &h
	}
	for _, id := range all {
		if id != cur {
			u.SwitchTo = append(u.SwitchTo, choice(id))
		}
	}
	return u
}

// usageFor reads what usageOf needs for one project.
func (s *Server) usageFor(p store.Project) (*usageView, error) {
	limits, err := s.st.AccountLimits(s.team.Now())
	if err != nil {
		return nil, err
	}
	if _, used := limits[accountID(p)]; !used && p.HomeAccount == nil && !p.LimitWait {
		return nil, nil
	}
	accounts, err := s.st.Accounts()
	if err != nil {
		return nil, err
	}
	return s.usageOf(p, limits, accounts), nil
}

func accountID(p store.Project) int64 {
	if p.AccountID == nil {
		return 0
	}
	return *p.AccountID
}

// switchAccount: POST /api/projects/{id}/switch-account {accountId} -> {later}: the project moves to another Claude
// account while its own is used up, and goes back by itself at the reset (team.SwitchAccount). later = it waits for
// the runs still working on the old account.
func (s *Server) switchAccount(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		AccountID int64 `json:"accountId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if _, err := s.accountRef(in.AccountID); err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(id); err != nil {
		fail(w, err)
		return
	}
	later, err := s.team.SwitchAccount(id, in.AccountID)
	if err != nil {
		fail(w, err)
		return
	}
	s.hub.Publish(id, "project", map[string]int64{"id": id})
	writeJSON(w, http.StatusOK, map[string]bool{"later": later})
}
