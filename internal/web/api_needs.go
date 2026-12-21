package web

import (
	"net/http"
	"sort"
	"time"

	"hobstack/internal/store"
	"hobstack/internal/team"
)

// needsLists: what waits for the user in one project ("Needs you"). getProject (the board) and GET /api/needs (the bell)
// build it through needsOf, so the two cannot disagree. Every list is non-nil (JSON [] rather than null).
type needsLists struct {
	Questions        []store.Question    `json:"questions"`
	Stuck            []team.StuckTask    `json:"stuck"`
	Access           []accessView        `json:"access"`
	AgentRequests    []agentRequestView  `json:"agentRequests"`
	MCPRequests      []mcpRequestView    `json:"mcpRequests"`
	ModRequests      []modRequestView    `json:"modRequests"`
	HookRequests     []hookRequestView   `json:"hookRequests"`
	WorkRequests     []workRequestView   `json:"workRequests"`
	FillIns          []store.FillIn      `json:"fillIns"`
	LibraryProposals []store.LibraryItem `json:"libraryProposals"`
}

// count: how many items the lists hold (the account error is counted by the caller)
func (n needsLists) count() int {
	return len(n.Questions) + len(n.Stuck) + len(n.Access) + len(n.AgentRequests) + len(n.MCPRequests) +
		len(n.ModRequests) + len(n.HookRequests) + len(n.WorkRequests) + len(n.FillIns) + len(n.LibraryProposals)
}

// latest: the time of the newest item that has one (fill-ins carry no time); zero when none
func (n needsLists) latest() time.Time {
	var t time.Time
	see := func(x time.Time) {
		if x.After(t) {
			t = x
		}
	}
	for _, x := range n.Questions {
		see(x.CreatedAt)
	}
	for _, x := range n.Stuck {
		see(x.Since)
	}
	for _, x := range n.Access {
		see(x.UpdatedAt)
	}
	for _, x := range n.AgentRequests {
		see(x.CreatedAt)
	}
	for _, x := range n.MCPRequests {
		see(x.CreatedAt)
	}
	for _, x := range n.ModRequests {
		see(x.CreatedAt)
	}
	for _, x := range n.HookRequests {
		see(x.CreatedAt)
	}
	for _, x := range n.WorkRequests {
		see(x.CreatedAt)
	}
	for _, x := range n.LibraryProposals {
		see(x.CreatedAt)
	}
	return t
}

// needsOf builds a project's needs lists. agents, tasks, stuck and fills come from card (already read there).
func (s *Server) needsOf(p store.Project, agents []store.Agent, tasks []store.Task, stuck []team.StuckTask, fills []store.FillIn) (needsLists, error) {
	n := needsLists{Stuck: stuck, FillIns: fills}
	var err error
	if n.Questions, err = s.st.ListOpenQuestions(p.ID); err != nil {
		return n, err
	}
	if n.Access, err = s.accessViews(p.ID, agents, tasks); err != nil {
		return n, err
	}
	if n.MCPRequests, err = s.mcpRequestViews(p.ID, agents, tasks); err != nil {
		return n, err
	}
	if n.ModRequests, err = s.modRequestViews(p.ID, agents, tasks); err != nil {
		return n, err
	}
	if n.HookRequests, err = s.hookRequestViews(p.ID, agents); err != nil {
		return n, err
	}
	if n.AgentRequests, err = s.agentRequestViews(p.ID, agents, tasks); err != nil {
		return n, err
	}
	if n.WorkRequests, err = s.workRequestViews(p.ID); err != nil {
		return n, err
	}
	if n.LibraryProposals, err = s.st.ListOpenProposals(p.ID); err != nil {
		return n, err
	}
	// the view builders already return non-nil lists; the store ones may not
	if n.Questions == nil {
		n.Questions = []store.Question{}
	}
	if n.Stuck == nil {
		n.Stuck = []team.StuckTask{}
	}
	if n.FillIns == nil {
		n.FillIns = []store.FillIn{}
	}
	if n.LibraryProposals == nil {
		n.LibraryProposals = []store.LibraryItem{}
	}
	return n, nil
}

// needsAgent: the little the bell needs to draw an agent's avatar
type needsAgent struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	IsLead bool   `json:"isLead"`
	IsRoot bool   `json:"isRoot"`
}

// needsProject: one project in GET /api/needs
type needsProject struct {
	ID           int64        `json:"id"`
	Name         string       `json:"name"`
	Avatar       string       `json:"avatar"`
	Needs        int          `json:"needs"` // the items, plus 1 for a failed Claude account
	AccountName  string       `json:"accountName"`
	AccountError string       `json:"accountError"`
	Usage        *usageView   `json:"usage,omitempty"` // the team waits for a usage limit (counts 1 when Waiting)
	Agents       []needsAgent `json:"agents"`
	needsLists
	latest time.Time
}

// getNeeds: GET /api/needs, everything that waits for the user in every project (the bell on the top bar).
// Only projects with something waiting, the one with the newest item first.
func (s *Server) getNeeds(w http.ResponseWriter, r *http.Request) {
	projects, err := s.st.ListProjects()
	if err != nil {
		fail(w, err)
		return
	}
	out := []needsProject{}
	total := 0
	for _, p := range projects {
		np, n, err := s.needsProjectOf(p)
		if err != nil {
			fail(w, err)
			return
		}
		if np.Needs == 0 {
			continue
		}
		np.needsLists, np.latest = n, n.latest()
		out = append(out, np)
		total += np.Needs
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].latest.Equal(out[j].latest) {
			return out[i].latest.After(out[j].latest)
		}
		return out[i].ID < out[j].ID
	})
	writeJSON(w, http.StatusOK, map[string]any{"total": total, "projects": out})
}

// needsProjectOf reads only what the bell needs of a project (no usage, activity, counts or links as card does: the bell
// polls every 15 s). Needs = the items plus 1 for a failed Claude account.
func (s *Server) needsProjectOf(p store.Project) (needsProject, needsLists, error) {
	np := needsProject{ID: p.ID, Name: p.Name, Avatar: p.Avatar, Agents: []needsAgent{}}
	agents, err := s.st.ListAgents(p.ID)
	if err != nil {
		return np, needsLists{}, err
	}
	tasks, err := s.st.ListTasks(p.ID)
	if err != nil {
		return np, needsLists{}, err
	}
	stuck, err := s.team.StuckTasks(p.ID, s.team.Now())
	if err != nil {
		return np, needsLists{}, err
	}
	// with Full autonomy the steps left to the user do not count (as in card)
	fills, err := s.st.ListFillIns(p.ID, !p.Autonomy)
	if err != nil {
		return np, needsLists{}, err
	}
	acct, err := s.st.ProjectAccount(p.ID)
	if err != nil {
		return np, needsLists{}, err
	}
	if acct != nil {
		np.AccountName, np.AccountError = acct.Name, acct.LastError
	}
	n, err := s.needsOf(p, agents, tasks, stuck, fills)
	if err != nil {
		return np, n, err
	}
	np.Needs = n.count()
	if np.AccountError != "" {
		np.Needs++
	}
	if p.Paused && p.LimitWait {
		if np.Usage, err = s.usageFor(p); err != nil {
			return np, n, err
		}
		np.Needs++
	}
	for _, a := range agents {
		r := store.RolesOf(a, agents)
		np.Agents = append(np.Agents, needsAgent{ID: a.ID, Name: a.Name, IsLead: r.IsLead, IsRoot: r.IsRoot})
	}
	return np, n, nil
}
