package moderator

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/mcp"
	"hobstack/internal/prompt"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

type fakeStarter struct {
	mu      sync.Mutex
	specs   []runner.Spec
	done    map[string]func(runner.Outcome)
	stopped []string
}

func (f *fakeStarter) Start(s runner.Spec, d func(runner.Outcome)) (*runner.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, s)
	f.done[s.ID] = d
	return nil, nil
}

func (f *fakeStarter) Stop(id string) error {
	f.mu.Lock()
	f.stopped = append(f.stopped, id)
	f.mu.Unlock()
	return nil
}

func (f *fakeStarter) finish(i int, o runner.Outcome) {
	f.mu.Lock()
	s := f.specs[i]
	d := f.done[s.ID]
	f.mu.Unlock()
	o.RunID = s.ID
	d(o)
}

type inner struct{ mcp.Backend }

func (inner) Resolve(string) (mcp.Caller, bool) { return mcp.Caller{}, false }

type env struct {
	m      *Manager
	f      *fakeStarter
	st     *store.Store
	p      store.Project
	lead   store.Agent
	rook   store.Agent
	topic  store.BrainstormTopic
	mod    store.BrainstormModeration
	timers []func()
	done   []int64 // moderation ids given to OnDone
	pub    int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := store.Project{Name: "Shop", Goal: "Sell things", Workdir: t.TempDir()}
	lead, err := st.CreateProject(&p)
	if err != nil {
		t.Fatal(err)
	}
	rook := store.Agent{ProjectID: p.ID, Name: "Rook", Role: "Dev", ParentID: &lead.ID, Model: "haiku"}
	if err := st.CreateAgent(&rook); err != nil {
		t.Fatal(err)
	}
	tp := store.BrainstormTopic{ProjectID: p.ID, Name: "Netcode", Participants: []int64{lead.ID, rook.ID}}
	if err := st.CreateTopic(&tp); err != nil {
		t.Fatal(err)
	}
	r := store.BrainstormRound{TopicID: tp.ID, Text: "How?"}
	if _, err := st.AddRound(&r, []int64{lead.ID, rook.ID}); err != nil {
		t.Fatal(err)
	}
	mod, err := st.AddModeration(tp.ID, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{f: &fakeStarter{done: map[string]func(runner.Outcome){}}, st: st, p: p, lead: lead, rook: rook, topic: tp, mod: mod}
	e.m = New(e.f, st, func(int64, int64) { e.pub++ }, "http://127.0.0.1:1", t.TempDir())
	e.m.after = func(_ time.Duration, fn func()) { e.timers = append(e.timers, fn) }
	e.m.OnDone(func(_, _, id int64) { e.done = append(e.done, id) })
	return e
}

func (e *env) start(t *testing.T) mcp.Caller {
	t.Helper()
	if err := e.m.Start(Input{ProjectID: e.p.ID, TopicID: e.topic.ID, ModerationID: e.mod.ID, Env: []string{"X=1"}, Turn: "the turn"}); err != nil {
		t.Fatal(err)
	}
	spec := e.f.specs[len(e.f.specs)-1]
	var cfg struct {
		MCPServers map[string]struct{ URL string } `json:"mcpServers"`
	}
	i := slices.Index(spec.Args, "--mcp-config")
	if err := json.Unmarshal([]byte(spec.Args[i+1]), &cfg); err != nil {
		t.Fatal(err)
	}
	url := cfg.MCPServers["team"].URL
	c, ok := e.m.Wrap(inner{}).Resolve(url[strings.LastIndex(url, "/")+1:])
	if !ok || c.ModerationID != e.mod.ID || c.ProjectID != e.p.ID {
		t.Fatalf("caller: %+v %v", c, ok)
	}
	return c
}

func (e *env) state(t *testing.T) store.BrainstormModeration {
	t.Helper()
	m, err := e.st.GetModeration(e.mod.ID)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestModeratorArgs(t *testing.T) {
	e := newEnv(t)
	e.start(t)
	spec := e.f.specs[0]
	args := strings.Join(spec.Args, " ")
	for _, want := range []string{"--model sonnet", "--strict-mcp-config", "--permission-mode dontAsk", "--setting-sources user"} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q: %s", want, args)
		}
	}
	if slices.Contains(spec.Args, "--resume") {
		t.Error("the moderator has no session")
	}
	if spec.Prompt != "the turn" || !slices.Equal(spec.Env, []string{"X=1"}) {
		t.Errorf("prompt / env: %q %v", spec.Prompt, spec.Env)
	}
	var set struct {
		Permissions struct{ Allow, Deny []string } `json:"permissions"`
	}
	if err := json.Unmarshal([]byte(spec.Args[slices.Index(spec.Args, "--settings")+1]), &set); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(set.Permissions.Allow, []string{"mcp__team__brainstorm_moderate"}) {
		t.Errorf("allow: %v", set.Permissions.Allow)
	}
	for _, d := range []string{"Read", "Glob", "Grep", "Bash", "Write", "Edit", "WebFetch", "WebSearch", "Agent", "Skill", "ToolSearch"} {
		if !slices.Contains(set.Permissions.Deny, d) {
			t.Errorf("deny lacks %s", d)
		}
	}
	if m := e.state(t); m.Status != "running" || m.RunID != spec.ID {
		t.Fatalf("state: %+v", m)
	}
	if err := e.m.Start(Input{ProjectID: e.p.ID, TopicID: e.topic.ID, ModerationID: e.mod.ID}); err == nil {
		t.Fatal("a second start of the same moderation")
	}
}

func good() mcp.ModerateInput {
	return mcp.ModerateInput{
		Headline: " Rollback wins, the tick rate is open ",
		Points: []mcp.PointIn{
			{Text: "Use rollback", Kind: "common", Agents: []string{"rook", "Ann"}},
			{Text: "30 Hz ticks", Kind: "disputed", Agents: []string{"Rook"}},
		},
		Dispute: &mcp.DisputeIn{Question: "Which tick rate?", Options: []mcp.OptionIn{
			{Agent: "ROOK", Title: "30 Hz", Text: "Cheaper"}, {Agent: "Ann", Title: "60 Hz"}}},
		Prompts: []string{"Compare costs"},
	}
}

func TestModerateValidates(t *testing.T) {
	e := newEnv(t)
	// the project's root lead is named after the project's default; rename for a stable name
	e.lead.Name = "Ann"
	if err := e.st.UpdateAgent(e.lead); err != nil {
		t.Fatal(err)
	}
	c := e.start(t)
	b := e.m.Wrap(inner{})

	bad := good()
	bad.Headline = strings.Repeat("h", 161)
	bad.Points[0].Agents = []string{"Nobody"}
	bad.Points[1].Text = strings.Repeat("p", 301)
	bad.Dispute.Options = append(bad.Dispute.Options, bad.Dispute.Options[0], bad.Dispute.Options[0], bad.Dispute.Options[0])
	bad.Prompts = []string{strings.Repeat("q", 81)}
	_, err := b.BrainstormModerate(c, bad)
	if err == nil {
		t.Fatal("accepted")
	}
	for _, want := range []string{"headline", "Nobody", "points[2].text", "options", "prompts[1]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q: %v", want, err)
		}
	}
	if m := e.state(t); m.Status != "running" {
		t.Fatalf("a rejected call changed the state: %s", m.Status)
	}

	out, err := b.BrainstormModerate(c, good())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Stop") {
		t.Errorf("result: %q", out)
	}
	m := e.state(t)
	if m.Status != "done" || m.Headline != "Rollback wins, the tick rate is open" || len(m.Points) != 2 ||
		!slices.Equal(m.Points[0].Agents, []int64{e.rook.ID, e.lead.ID}) || m.Dispute == nil ||
		m.Dispute.Options[0].Agent != e.rook.ID || m.Dispute.Options[1].Agent != e.lead.ID || len(m.Prompts) != 1 {
		t.Fatalf("saved: %+v", m)
	}
	if _, err := b.BrainstormModerate(c, good()); err == nil {
		t.Fatal("a second call")
	}

	// the run ends: the cost goes on the row, OnDone is told
	e.f.finish(0, runner.Outcome{Status: "done", CostUSD: 0.02})
	m = e.state(t)
	if m.Status != "done" || m.CostUSD != 0.02 {
		t.Fatalf("after finish: %+v", m)
	}
	if !slices.Equal(e.done, []int64{e.mod.ID}) {
		t.Fatalf("on done: %v", e.done)
	}
	// the token is gone
	if _, err := b.BrainstormModerate(c, good()); err == nil {
		t.Fatal("a call after the run")
	}
}

func TestModerateNotForOthers(t *testing.T) {
	e := newEnv(t)
	b := e.m.Wrap(inner{Backend: refusing{}})
	if _, err := b.BrainstormModerate(mcp.Caller{ProjectID: e.p.ID, AgentID: e.rook.ID}, good()); err == nil || err.Error() != "inner" {
		t.Fatalf("not the moderator: %v", err)
	}
}

type refusing struct{ mcp.Backend }

func (refusing) BrainstormModerate(mcp.Caller, mcp.ModerateInput) (string, error) {
	return "", errInner
}

var errInner = &innerErr{}

type innerErr struct{}

func (*innerErr) Error() string { return "inner" }

func TestModeratorNoAnswer(t *testing.T) {
	e := newEnv(t)
	e.start(t)
	e.f.finish(0, runner.Outcome{Status: "done", Result: "I think...", CostUSD: 0.01})
	m := e.state(t)
	if m.Status != "failed" || m.Error != "The moderator gave no answer." || m.CostUSD != 0.01 {
		t.Fatalf("state: %+v", m)
	}
	if !slices.Equal(e.done, []int64{e.mod.ID}) {
		t.Fatalf("on done: %v", e.done)
	}
}

func TestModeratorTimeoutAndStop(t *testing.T) {
	e := newEnv(t)
	e.start(t)
	e.timers[0]()
	if len(e.f.stopped) != 1 {
		t.Fatalf("stopped: %v", e.f.stopped)
	}
	e.f.finish(0, runner.Outcome{Status: "stopped"})
	if m := e.state(t); m.Status != "failed" || !strings.Contains(m.Error, "too long") {
		t.Fatalf("timeout: %+v", m)
	}

	e.start(t)
	if err := e.m.Stop(e.mod.ID); err != nil {
		t.Fatal(err)
	}
	e.f.finish(1, runner.Outcome{Status: "stopped"})
	if m := e.state(t); m.Status != "failed" || m.Error != "Stopped." {
		t.Fatalf("stop: %+v", m)
	}
	if err := e.m.Stop(e.mod.ID); err != nil {
		t.Fatal("nothing running is not an error")
	}
}

func TestTurnIsNeutral(t *testing.T) {
	c := prompt.DebateContext{Topic: "Netcode", Question: "How do we sync?", Rounds: []prompt.DebateRound{
		{N: 1, Kind: "ask", Answers: []prompt.DebateAnswer{{Author: "Rook", Stance: "rollback", Title: "Rollback",
			Fragments: []prompt.DebateFragment{{Label: "Predict", Text: "Predict inputs."}}}}},
		{N: 2, Kind: "react", Reactions: []prompt.DebateReaction{{Author: "Ann", To: "Rook", Tone: "dispute", Text: "Too costly."}}},
	}}
	turn := Turn(c, []string{"Ann", "Rook"})
	for _, want := range []string{"neutral", "Netcode", "How do we sync?", "Predict inputs.", "Ann -> Rook (dispute): Too costly.",
		"Participants: Ann, Rook", "common", "single", "disputed", "2-4 options", "3", "brainstorm_moderate", "Round 2"} {
		if !strings.Contains(turn, want) {
			t.Errorf("turn lacks %q:\n%s", want, turn)
		}
	}
}

// An agent that answered the round and then left the topic can still be named in the reading.
func TestModerateNamesRoundAuthors(t *testing.T) {
	e := newEnv(t)
	cards, err := e.st.TopicCards(e.topic.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		if c.AgentID != e.rook.ID {
			continue
		}
		if err := e.st.SetCardState(c.ID, store.CardRunning, "r", ""); err != nil {
			t.Fatal(err)
		}
		if err := e.st.FinishAnswer(c.ID, "s", "t", "sum", "", []store.BrainstormFragment{{Label: "L", Text: "T"}}); err != nil {
			t.Fatal(err)
		}
	}
	e.topic.Participants = []int64{e.lead.ID}
	if err := e.st.UpdateTopic(e.topic); err != nil {
		t.Fatal(err)
	}
	c := e.start(t)
	in := mcp.ModerateInput{Headline: "Rook alone", Points: []mcp.PointIn{{Text: "rollback", Kind: "single", Agents: []string{"Rook"}}}}
	if _, err := e.m.Wrap(inner{}).BrainstormModerate(c, in); err != nil {
		t.Fatal(err)
	}
	if m := e.state(t); len(m.Points) != 1 || len(m.Points[0].Agents) != 1 || m.Points[0].Agents[0] != e.rook.ID {
		t.Fatalf("points: %+v", m.Points)
	}
}
