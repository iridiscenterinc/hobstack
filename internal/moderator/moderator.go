// Package moderator runs the neutral moderator of a brainstorm debate (spec: Brainstorm as a debate, "The
// moderator"): when every card of a round has ended, a short Claude run reads the round and saves, through the MCP
// tool brainstorm_moderate, where the team stands (common / single / disputed points, at most one dispute for the
// user, suggested prompts). It is a HobStack run, not an agent (modeled on internal/codenotes): no built-in tools, no
// session, the project's Claude account, its cost only on the moderation row. The run's state lives in memory; the
// moderation row (store.BrainstormModeration) holds the result. team decides when it runs (checkRound) and what
// follows it (OnDone).
package moderator

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"hobstack/internal/mcp"
	"hobstack/internal/prompt"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// Timeout: a moderation reads a few answers; past it the run is stopped and the moderation fails (Retry).
const Timeout = 5 * time.Minute

// Model: the moderator has no picker.
const Model = "sonnet"

// The length limits of brainstorm_moderate (the mcp parser checks the shape; counts are checked here too).
const (
	maxHeadline    = 160
	maxPoints      = 15
	maxPointText   = 300
	maxQuestion    = 300
	maxOptionTitle = 120
	maxOptionText  = 600
	maxPrompts     = 3
	maxPrompt      = 80
)

var ErrBusy = errors.New("the moderator is already running on this round")

type Starter interface {
	Start(spec runner.Spec, onDone func(runner.Outcome)) (*runner.Run, error)
	Stop(runID string) error
}

// Input is one moderation to run. Turn is the whole debate as the moderator sees it (team builds it with Turn).
type Input struct {
	ProjectID, TopicID, ModerationID int64
	Env                              []string // the project's Claude account (nil = Default)
	Turn                             string
}

type run struct {
	projectID, topicID, moderationID int64
	runID, token                     string
	timedOut                         bool
}

type Manager struct {
	starter  Starter
	db       *store.Store
	publish  func(projectID, topicID int64)
	baseURL  string
	tempRoot string
	// after: the clock (replaced in tests); starts fn after d
	after func(d time.Duration, fn func())

	mu     sync.Mutex
	runs   map[int64]*run  // by moderation: one run per moderation at a time
	tokens map[string]*run // the run's MCP token
	onDone func(projectID, topicID, moderationID int64)
}

// New: publish is called after every change of a moderation (the SSE event "brainstorm"); tempRoot holds the
// run's working folder (it reads no project folder).
func New(st Starter, db *store.Store, publish func(projectID, topicID int64), baseURL, tempRoot string) *Manager {
	return &Manager{starter: st, db: db, publish: publish, baseURL: baseURL, tempRoot: tempRoot,
		after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) },
		runs:  map[int64]*run{}, tokens: map[string]*run{}}
}

// OnDone sets what runs after every moderator run ends (done or failed), outside any lock of this package.
func (m *Manager) OnDone(fn func(projectID, topicID, moderationID int64)) {
	m.mu.Lock()
	m.onDone = fn
	m.mu.Unlock()
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Start sets the moderation running and starts its run. Before it returns the moderation is running, or failed
// with the reason when the run could not start.
func (m *Manager) Start(in Input) error {
	m.mu.Lock()
	if _, busy := m.runs[in.ModerationID]; busy {
		m.mu.Unlock()
		return ErrBusy
	}
	r := &run{projectID: in.ProjectID, topicID: in.TopicID, moderationID: in.ModerationID, runID: runner.NewID(), token: randomHex(16)}
	m.runs[r.moderationID] = r
	m.tokens[r.token] = r
	m.mu.Unlock()

	fail := func(err error) error {
		m.mu.Lock()
		m.drop(r)
		m.mu.Unlock()
		_ = m.db.SetModerationState(r.moderationID, "failed", "", "Could not start the moderator: "+err.Error())
		m.publish(r.projectID, r.topicID)
		return err
	}
	if err := m.db.SetModerationState(r.moderationID, "running", r.runID, ""); err != nil {
		m.mu.Lock()
		m.drop(r)
		m.mu.Unlock()
		return err
	}
	dir := filepath.Join(m.tempRoot, "moderator")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fail(err)
	}
	spec := runner.Spec{ID: r.runID, Key: fmt.Sprintf("moderator-%d", r.moderationID), Dir: dir,
		Args: m.args(r), Prompt: in.Turn, Env: in.Env}
	if _, err := m.starter.Start(spec, func(o runner.Outcome) { m.finish(r, o) }); err != nil {
		return fail(err)
	}
	m.after(Timeout, func() {
		m.mu.Lock()
		running := m.runs[r.moderationID] == r
		if running {
			r.timedOut = true
		}
		m.mu.Unlock()
		if running {
			m.starter.Stop(r.runID)
		}
	})
	m.publish(r.projectID, r.topicID)
	return nil
}

func (m *Manager) args(r *run) []string {
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{
		"allow": []string{"mcp__team__brainstorm_moderate"},
		// no built-in tool: everything it needs is in the turn
		"deny": []string{"Read", "Glob", "Grep", "LS", "Write", "Edit", "MultiEdit", "NotebookEdit", "Bash",
			"WebFetch", "WebSearch", "Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TodoWrite", "Skill", "ToolSearch"},
	}})
	return []string{
		"-p", // the turn goes on stdin (runner.Spec.Prompt): Windows caps a command line at 32767 characters
		"--output-format", "stream-json", "--verbose",
		"--model", Model,
		"--append-system-prompt", systemPrompt,
		"--setting-sources", "user",
		"--permission-mode", "dontAsk",
		"--settings", string(settings),
		"--mcp-config", prompt.MCPConfig(m.baseURL+"/mcp/"+r.token, nil),
		"--strict-mcp-config",
	}
}

// drop forgets the run; called with m.mu held
func (m *Manager) drop(r *run) {
	if m.runs[r.moderationID] == r {
		delete(m.runs, r.moderationID)
	}
	delete(m.tokens, r.token)
}

func (m *Manager) finish(r *run, o runner.Outcome) {
	m.mu.Lock()
	if m.runs[r.moderationID] != r {
		m.mu.Unlock()
		return
	}
	m.drop(r)
	timedOut := r.timedOut
	onDone := m.onDone
	m.mu.Unlock()

	mod, err := m.db.GetModeration(r.moderationID)
	if err != nil {
		return // the topic was deleted meanwhile
	}
	// a moderation that saved its reading stays done, whatever happened to the process afterwards
	if mod.Status != "done" {
		msg := ""
		switch {
		case timedOut:
			msg = "The moderator took too long (5 min)."
		case o.Status == "stopped":
			msg = "Stopped."
		case o.Status == "failed":
			msg = firstNonEmpty(o.Error, o.Result, "The moderator run failed.")
		default:
			msg = "The moderator gave no answer."
		}
		_ = m.db.SetModerationState(r.moderationID, "failed", o.RunID, msg)
	}
	_ = m.db.AddModerationCost(r.moderationID, o.CostUSD)
	m.publish(r.projectID, r.topicID)
	if onDone != nil {
		onDone(r.projectID, r.topicID, r.moderationID)
	}
}

// Stop stops the moderation's run (it ends failed, with Retry); nothing running is not an error.
func (m *Manager) Stop(moderationID int64) error {
	m.mu.Lock()
	r, ok := m.runs[moderationID]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return m.starter.Stop(r.runID)
}

func (m *Manager) Wrap(inner mcp.Backend) mcp.Backend { return &backend{Backend: inner, m: m} }

type backend struct {
	mcp.Backend
	m *Manager
}

func (b *backend) Resolve(token string) (mcp.Caller, bool) {
	b.m.mu.Lock()
	r, ok := b.m.tokens[token]
	b.m.mu.Unlock()
	if ok {
		return mcp.Caller{ProjectID: r.projectID, RunID: r.runID, ModerationID: r.moderationID}, true
	}
	return b.Backend.Resolve(token)
}

// problems collects every problem of the call, so the moderator fixes them in one go.
type problems []string

func (p *problems) add(format string, a ...any) { *p = append(*p, fmt.Sprintf(format, a...)) }

// text trims a field and checks its length in characters (min 0 = optional).
func (p *problems) text(field, v string, min, max int) string {
	v = strings.TrimSpace(v)
	n := utf8.RuneCountInString(v)
	switch {
	case n < min:
		p.add("%s is required", field)
	case n > max:
		p.add("%s is too long: %d characters, at most %d", field, n, max)
	}
	return v
}

// BrainstormModerate saves the moderator's reading on its moderation. Every problem comes back in one error.
func (b *backend) BrainstormModerate(c mcp.Caller, in mcp.ModerateInput) (string, error) {
	if c.ModerationID == 0 {
		return b.Backend.BrainstormModerate(c, in)
	}
	b.m.mu.Lock()
	r, ok := b.m.runs[c.ModerationID]
	b.m.mu.Unlock()
	if !ok || r.runID != c.RunID {
		return "", errors.New("this run is no longer running")
	}
	mod, err := b.m.db.GetModeration(c.ModerationID)
	if err != nil {
		return "", err
	}
	if mod.Status != "running" || mod.RunID != c.RunID {
		return "", errors.New("You already gave your reading of this round. Stop here.")
	}
	names, list, err := b.participants(mod)
	if err != nil {
		return "", err
	}
	var p problems
	find := func(field, name string) (int64, bool) {
		id, ok := names[strings.ToLower(strings.TrimSpace(name))]
		if !ok {
			p.add("%s: %q is not a participant of this topic (participants: %s)", field, strings.TrimSpace(name), list)
		}
		return id, ok
	}
	out := store.BrainstormModeration{CostUSD: mod.CostUSD, Points: []store.ModPoint{}, Prompts: []string{}}
	out.Headline = p.text("headline", in.Headline, 1, maxHeadline)
	if len(in.Points) > maxPoints {
		p.add("points has %d items, at most %d", len(in.Points), maxPoints)
	}
	for i, pt := range in.Points {
		path := fmt.Sprintf("points[%d].", i+1)
		x := store.ModPoint{Text: p.text(path+"text", pt.Text, 1, maxPointText), Kind: strings.TrimSpace(pt.Kind), Agents: []int64{}}
		if len(pt.Agents) == 0 {
			p.add("%sagents needs at least one participant", path)
		}
		for j, name := range pt.Agents {
			if id, ok := find(fmt.Sprintf("%sagents[%d]", path, j+1), name); ok && !slices.Contains(x.Agents, id) {
				x.Agents = append(x.Agents, id)
			}
		}
		out.Points = append(out.Points, x)
	}
	if d := in.Dispute; d != nil {
		dis := &store.ModDispute{Question: p.text("dispute.question", d.Question, 1, maxQuestion), Options: []store.ModOption{}}
		if n := len(d.Options); n < 2 || n > 4 {
			p.add("dispute.options needs 2-4 items, got %d", n)
		}
		for i, o := range d.Options {
			path := fmt.Sprintf("dispute.options[%d].", i+1)
			id, _ := find(path+"agent", o.Agent)
			dis.Options = append(dis.Options, store.ModOption{Agent: id,
				Title: p.text(path+"title", o.Title, 1, maxOptionTitle), Text: p.text(path+"text", o.Text, 0, maxOptionText)})
		}
		out.Dispute = dis
	}
	if len(in.Prompts) > maxPrompts {
		p.add("prompts has %d items, at most %d", len(in.Prompts), maxPrompts)
	}
	for i, s := range in.Prompts {
		out.Prompts = append(out.Prompts, p.text(fmt.Sprintf("prompts[%d]", i+1), s, 1, maxPrompt))
	}
	if len(p) > 0 {
		return "", errors.New(strings.Join(p, "; "))
	}
	if err := b.m.db.FinishModeration(mod.ID, out); err != nil {
		return "", err
	}
	b.m.publish(r.projectID, r.topicID)
	return "Your reading of the round is saved. Stop here.", nil
}

// participants maps the names the reading may use by lower case: the topic's participants that still exist, then
// the authors of the round's finished cards (an agent that answered and then left the topic or the project).
// It also lists the names.
func (b *backend) participants(mod store.BrainstormModeration) (map[string]int64, string, error) {
	topic, err := b.m.db.GetTopic(mod.TopicID)
	if err != nil {
		return nil, "", err
	}
	agents, err := b.m.db.ListAgents(topic.ProjectID)
	if err != nil {
		return nil, "", err
	}
	byName := map[string]int64{}
	var names []string
	for _, a := range store.TeamOrder(agents) {
		if slices.Contains(topic.Participants, a.ID) {
			byName[strings.ToLower(a.Name)] = a.ID
			names = append(names, a.Name)
		}
	}
	cards, err := b.m.db.TopicCards(mod.TopicID)
	if err != nil {
		return nil, "", err
	}
	for _, c := range cards {
		if c.RoundID != mod.RoundID || c.Status != store.CardDone || c.Superseded || c.VerdictID != nil {
			continue
		}
		a, err := b.m.db.GetAgent(c.AgentID) // a deleted agent still has its row
		if err != nil {
			continue
		}
		if _, ok := byName[strings.ToLower(a.Name)]; !ok {
			byName[strings.ToLower(a.Name)] = a.ID
			names = append(names, a.Name)
		}
	}
	return byName, strings.Join(names, ", "), nil
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
