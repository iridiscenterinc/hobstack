package assistant

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/appprefs"
	"hobstack/internal/mcp"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

type fakeStarter struct {
	mu      sync.Mutex
	specs   []runner.Spec
	done    map[string]func(runner.Outcome)
	stopped []string
	fail    error // the next Start fails with it
}

func (f *fakeStarter) Start(s runner.Spec, d func(runner.Outcome)) (*runner.Run, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		err := f.fail
		f.fail = nil
		return nil, err
	}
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

func (f *fakeStarter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.specs)
}

func (f *fakeStarter) finish(i int, o runner.Outcome) {
	f.mu.Lock()
	s := f.specs[i]
	d := f.done[s.ID]
	f.mu.Unlock()
	o.RunID = s.ID
	d(o)
}

type env struct {
	m      *Manager
	f      *fakeStarter
	st     *store.Store
	prefs  appprefs.Assistant
	mu     sync.Mutex
	events []Event
	log    []string
	api    func(path string) (int, []byte)
	// onPublish runs after each event is recorded, outside e.mu (it may call the Manager)
	onPublish func(Event)
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e := &env{f: &fakeStarter{done: map[string]func(runner.Outcome){}}, st: st}
	e.m = New(Deps{
		Starter: e.f, DB: st, BaseURL: "http://127.0.0.1:1", Dir: filepath.Join(t.TempDir(), "assistant"),
		Prefs:      func() appprefs.Assistant { return e.prefs },
		AccountEnv: func(id int64) ([]string, error) { return nil, nil },
		APIGet: func(path string) (int, []byte) {
			if e.api != nil {
				return e.api(path)
			}
			return 200, []byte(`{}`)
		},
		LogTail: func(n int) []string {
			if n > len(e.log) {
				n = len(e.log)
			}
			return e.log[len(e.log)-n:]
		},
		Publish: func(ev Event) {
			e.mu.Lock()
			e.events = append(e.events, ev)
			hook := e.onPublish
			e.mu.Unlock()
			if hook != nil {
				hook(ev)
			}
		},
	})
	return e
}

func (e *env) eventsOf(kind string) []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Event
	for _, ev := range e.events {
		if ev.Kind == kind {
			out = append(out, ev)
		}
	}
	return out
}

func (e *env) messages(t *testing.T) []store.AssistantMessage {
	t.Helper()
	list, err := e.st.AssistantMessages(0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// caller resolves the MCP token of the latest run through the wrapped backend
func (e *env) caller(t *testing.T) (mcp.Backend, mcp.Caller) {
	t.Helper()
	spec := e.f.specs[len(e.f.specs)-1]
	i := slices.Index(spec.Args, "--mcp-config")
	var cfg struct {
		MCPServers map[string]struct {
			URL string `json:"url"`
		} `json:"mcpServers"`
	}
	json.Unmarshal([]byte(spec.Args[i+1]), &cfg)
	url := cfg.MCPServers["team"].URL
	b := e.m.Wrap(inner{})
	c, ok := b.Resolve(url[strings.LastIndex(url, "/")+1:])
	if !ok || c.AssistantRunID != spec.ID {
		t.Fatalf("unresolved token: %+v", c)
	}
	return b, c
}

type inner struct{ mcp.Backend }

func (inner) Resolve(string) (mcp.Caller, bool) { return mcp.Caller{}, false }

func TestSendStartsOneRun(t *testing.T) {
	e := newEnv(t)
	if _, err := e.m.Send("first question", Page{Route: "#/"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Send("second question", Page{Route: "#/library"}); err != nil {
		t.Fatal(err)
	}
	if e.f.count() != 1 {
		t.Fatalf("starts = %d", e.f.count())
	}
	if !strings.Contains(e.f.specs[0].Prompt, "first question") || strings.Contains(e.f.specs[0].Prompt, "second question") {
		t.Fatalf("first prompt: %s", e.f.specs[0].Prompt)
	}
	if !e.m.Status().Working {
		t.Fatal("not working")
	}
	e.f.finish(0, runner.Outcome{Status: "done", Result: "answer one", SessionID: "s1"})
	if e.f.count() != 2 {
		t.Fatalf("the queued message did not start a run: %d", e.f.count())
	}
	p := e.f.specs[1].Prompt
	if !strings.Contains(p, "second question") || strings.Contains(p, "first question") || !strings.Contains(p, "#/library") {
		t.Fatalf("second prompt: %s", p)
	}
	if !slices.Contains(e.f.specs[1].Args, "--resume") {
		t.Fatal("the second run does not resume the session")
	}
	e.f.finish(1, runner.Outcome{Status: "done", Result: "answer two", SessionID: "s1"})
	if e.m.Status().Working || e.f.count() != 2 {
		t.Fatal("still working")
	}
	if _, err := e.m.Send("  ", Page{}); err == nil {
		t.Fatal("empty message accepted")
	}
}

func TestQueuedMessagesGoTogetherAfterAFailure(t *testing.T) {
	e := newEnv(t)
	e.m.Send("one", Page{})
	e.m.Send("two", Page{})
	e.m.Send("three", Page{})
	e.f.finish(0, runner.Outcome{Status: "failed", Error: "boom"})
	if e.f.count() != 2 {
		t.Fatalf("starts = %d", e.f.count())
	}
	p := e.f.specs[1].Prompt
	if !strings.Contains(p, "two") || !strings.Contains(p, "three") || strings.Index(p, "two") > strings.Index(p, "three") {
		t.Fatalf("prompt: %s", p)
	}
}

func TestRunArgs(t *testing.T) {
	e := newEnv(t)
	e.m.Send("hi", Page{})
	s := e.f.specs[0]
	if s.Key != "assistant" || s.Prompt == "" || slices.Contains(s.Args, s.Prompt) {
		t.Fatalf("spec: key %q, prompt in args %v", s.Key, slices.Contains(s.Args, s.Prompt))
	}
	args := strings.Join(s.Args, " ")
	for _, want := range []string{"--permission-mode dontAsk", "--strict-mcp-config", "--setting-sources user", "--model sonnet", "--output-format stream-json"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(args, "--effort") || strings.Contains(args, "--resume") {
		t.Errorf("unexpected flags: %s", args)
	}
	i := slices.Index(s.Args, "--settings")
	var set struct {
		Permissions struct{ Allow, Deny []string } `json:"permissions"`
	}
	json.Unmarshal([]byte(s.Args[i+1]), &set)
	// the only built-in tools: WebFetch, to read the pages the user links to, and ToolSearch, which loads it
	for _, a := range set.Permissions.Allow {
		if !strings.HasPrefix(a, "mcp__team__") && a != "WebFetch" && a != "ToolSearch" {
			t.Errorf("built-in tool allowed: %s", a)
		}
	}
	if len(set.Permissions.Allow) != len(toolNames)+len(changeTools)+2 || !slices.Contains(set.Permissions.Allow, "WebFetch") {
		t.Errorf("allow = %v", set.Permissions.Allow)
	}
	if slices.Contains(set.Permissions.Deny, "WebFetch") || slices.Contains(set.Permissions.Deny, "ToolSearch") {
		t.Error("WebFetch or ToolSearch denied")
	}
	for _, d := range []string{"Read", "Glob", "Grep", "LS", "Write", "Edit", "MultiEdit", "NotebookEdit", "Bash", "WebSearch", "Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TodoWrite", "Skill"} {
		if !slices.Contains(set.Permissions.Deny, d) {
			t.Errorf("deny lacks %s", d)
		}
	}
	if j := slices.Index(s.Args, "--append-system-prompt"); j < 0 || s.Args[j+1] != systemPrompt {
		t.Error("no system prompt")
	}
	e.f.finish(0, runner.Outcome{Status: "done", Result: "ok", SessionID: "sess-1"})

	// effort and model from the prefs; the saved session is resumed while the hash matches
	e.prefs = appprefs.Assistant{Model: "opus", Effort: "high"}
	e.m.Send("again", Page{})
	args = strings.Join(e.f.specs[1].Args, " ")
	for _, want := range []string{"--model opus", "--effort high", "--resume sess-1"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	e.f.finish(1, runner.Outcome{Status: "done", Result: "ok", SessionID: "sess-1"})

	// another system prompt hash: a new session
	e.st.SetAssistantSession("sess-1", "old-hash")
	e.m.Send("third", Page{})
	if slices.Contains(e.f.specs[2].Args, "--resume") {
		t.Error("resumed a session of another system prompt")
	}
}

func TestRunEnvFromAccount(t *testing.T) {
	e := newEnv(t)
	e.m.d.AccountEnv = func(id int64) ([]string, error) {
		if id == 7 {
			return []string{"CLAUDE_CODE_OAUTH_TOKEN=x"}, nil
		}
		return nil, errors.New("the account no longer exists")
	}
	e.prefs.AccountID = 7
	e.m.Send("hi", Page{})
	if len(e.f.specs) != 1 || len(e.f.specs[0].Env) != 1 {
		t.Fatalf("env: %+v", e.f.specs)
	}
	e.f.finish(0, runner.Outcome{Status: "done"})
	e.prefs.AccountID = 9
	e.m.Send("hi", Page{})
	if e.f.count() != 1 || e.m.Status().Error == "" {
		t.Fatalf("a deleted account started a run: %+v", e.m.Status())
	}
}

func TestTurnHasPageAndMode(t *testing.T) {
	page := Page{Route: "#/p/3/tasks", ProjectName: "SelfAWB", Section: "Tasks", TaskRef: "T-9", ProjectID: 3}
	got := turn(page, "", []string{"#4 Update Shop: the user applied it."}, []store.AssistantMessage{{Role: "user", Text: "why is it stuck?"}})
	for _, want := range []string{
		"The user is on: #/p/3/tasks (SelfAWB › Tasks › T-9)",
		"Mode: not chosen (every change waits for the user's Apply)",
		"Since your last turn:\n- #4 Update Shop: the user applied it.",
		"why is it stuck?",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	got = turn(Page{Route: "#/library"}, "mixed", nil, []store.AssistantMessage{{Text: "alpha-msg"}, {Text: "beta-msg"}})
	if strings.Contains(got, "Since your last turn") {
		t.Errorf("notes without notes: %s", got)
	}
	if !strings.Contains(got, "Mode: mixed") || !strings.Contains(got, "The user is on: #/library") {
		t.Errorf("turn: %s", got)
	}
	if a, b := strings.Index(got, "alpha-msg"), strings.Index(got, "beta-msg"); a < 0 || b < a {
		t.Errorf("order: %s", got)
	}
}

func TestFinishSavesAnswerSessionSpend(t *testing.T) {
	e := newEnv(t)
	e.m.Send("hi", Page{})
	e.f.finish(0, runner.Outcome{Status: "done", Result: "Hello **there**", SessionID: "s-9", CostUSD: 0.25})
	msgs := e.messages(t)
	if len(msgs) != 2 || msgs[1].Role != "assistant" || msgs[1].Text != "Hello **there**" || msgs[1].RunID != e.f.specs[0].ID {
		t.Fatalf("messages: %+v", msgs)
	}
	st, _ := e.st.AssistantState()
	if st.SessionID != "s-9" || st.SystemHash != systemHash() || st.SpendTotalUSD != 0.25 {
		t.Fatalf("state: %+v", st)
	}
	if len(e.eventsOf("message")) < 2 || len(e.eventsOf("status")) < 2 {
		t.Fatalf("events: %+v", e.events)
	}
	// a stopped run: "Stopped.", no session
	e.st.SetAssistantSession("", "")
	e.m.Send("again", Page{})
	e.f.finish(1, runner.Outcome{Status: "stopped", SessionID: "s-10", CostUSD: 0.1})
	msgs = e.messages(t)
	if msgs[len(msgs)-1].Text != "Stopped." {
		t.Fatalf("stopped: %+v", msgs[len(msgs)-1])
	}
	st, _ = e.st.AssistantState()
	if st.SessionID != "" || st.SpendTotalUSD < 0.34 {
		t.Fatalf("state after stop: %+v", st)
	}
}

func TestFinishAuthErrorMessage(t *testing.T) {
	e := newEnv(t)
	acc, err := e.st.AddAccount("Work", "sk-ant-oat01-aaaaaaaaaaaaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	e.prefs.AccountID = acc.ID
	e.m.Send("hi", Page{})
	e.f.finish(0, runner.Outcome{Status: "failed", Error: "Invalid API key · Please run /login", SessionID: "s-1"})
	msgs := e.messages(t)
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || !strings.Contains(last.Text, "I can't sign in to Claude (account Work)") ||
		!strings.Contains(last.Text, "#/settings/accounts") {
		t.Fatalf("message: %+v", last)
	}
	if st, _ := e.st.AssistantState(); st.SessionID != "" {
		t.Fatalf("session saved: %+v", st)
	}
	// a plain failure says what failed, redacted
	e.m.Send("hi", Page{})
	e.f.finish(1, runner.Outcome{Status: "failed", Error: "crashed at /mcp/0123456789abcdef0\nsecond line"})
	msgs = e.messages(t)
	last = msgs[len(msgs)-1]
	if strings.Contains(last.Text, "0123456789abcdef0") || strings.Contains(last.Text, "second line") || !strings.Contains(last.Text, "crashed") {
		t.Fatalf("failure: %q", last.Text)
	}
}

func TestStartErrorIsAMessage(t *testing.T) {
	e := newEnv(t)
	e.f.fail = runner.ErrNoClaude
	if _, err := e.m.Send("hi", Page{}); err != nil {
		t.Fatalf("send: %v", err)
	}
	msgs := e.messages(t)
	last := msgs[len(msgs)-1]
	if last.Role != "event" || !strings.Contains(last.Text, "Claude Code is not installed or not found.") ||
		!strings.Contains(last.Text, "start page") {
		t.Fatalf("message: %+v", msgs)
	}
	if st := e.m.Status(); st.Working || st.Error == "" {
		t.Fatalf("status: %+v", st)
	}
	// the next Send retries, with the message that could not go
	e.m.Send("hello again", Page{})
	if e.f.count() != 1 {
		t.Fatalf("starts = %d", e.f.count())
	}
	if p := e.f.specs[0].Prompt; !strings.Contains(p, "hello again") || !strings.Contains(p, "hi") {
		t.Fatalf("prompt: %s", p)
	}
	if st := e.m.Status(); !st.Working || st.Error != "" {
		t.Fatalf("status: %+v", st)
	}
}

func TestNewChatRefusedWhileWorking(t *testing.T) {
	e := newEnv(t)
	e.m.Send("hi", Page{})
	if err := e.m.NewChat(); !errors.Is(err, ErrWorking) || !strings.Contains(err.Error(), "Stop it first") {
		t.Fatalf("new chat while working: %v", err)
	}
	e.f.finish(0, runner.Outcome{Status: "done", Result: "ok", SessionID: "s1"})
	if err := e.m.NewChat(); err != nil {
		t.Fatal(err)
	}
	st, _ := e.st.AssistantState()
	if st.SessionID != "" || st.ChatFrom == 0 {
		t.Fatalf("state: %+v", st)
	}
	e.m.Send("fresh", Page{})
	if slices.Contains(e.f.specs[1].Args, "--resume") {
		t.Fatal("resumed after New chat")
	}
}

func TestStop(t *testing.T) {
	e := newEnv(t)
	if err := e.m.Stop(); err != nil {
		t.Fatalf("stop with nothing running: %v", err)
	}
	e.m.Send("hi", Page{})
	e.m.Send("queued", Page{})
	if err := e.m.Stop(); err != nil {
		t.Fatal(err)
	}
	if len(e.f.stopped) != 1 || e.f.stopped[0] != e.f.specs[0].ID {
		t.Fatalf("stopped: %v", e.f.stopped)
	}
	e.f.finish(0, runner.Outcome{Status: "stopped"})
	// the queued message is not lost: it starts the next run
	if e.f.count() != 2 || !strings.Contains(e.f.specs[1].Prompt, "queued") {
		t.Fatalf("queued message lost: %d", e.f.count())
	}
}

func TestStaleCallerRefused(t *testing.T) {
	e := newEnv(t)
	e.m.Send("hi", Page{})
	b, c := e.caller(t)
	e.f.finish(0, runner.Outcome{Status: "done"})
	ab := b.(mcp.AssistantBackend)
	if _, err := ab.AssistantTool(c, "get_overview", nil); err == nil {
		t.Fatal("a finished run's tool call accepted")
	}
	if _, ok := b.Resolve("nope"); ok {
		t.Fatal("unknown token resolved")
	}
}

func TestRunTimeout(t *testing.T) {
	old := RunTimeout
	RunTimeout = 20 * time.Millisecond
	t.Cleanup(func() { RunTimeout = old })
	e := newEnv(t)
	e.m.Send("slow question", Page{})
	e.m.Send("next question", Page{})
	deadline := time.Now().Add(2 * time.Second)
	for {
		e.f.mu.Lock()
		n := len(e.f.stopped)
		e.f.mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the run was not stopped")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if e.f.stopped[0] != e.f.specs[0].ID {
		t.Fatalf("stopped %v", e.f.stopped)
	}
	e.f.finish(0, runner.Outcome{Status: "stopped"})
	msgs := e.messages(t)
	var answer string
	for _, m := range msgs {
		if m.Role == "assistant" {
			answer = m.Text
		}
	}
	if answer != "The answer took too long and was stopped. Ask again." {
		t.Fatalf("answer: %q", answer)
	}
	if e.f.count() != 2 || !strings.Contains(e.f.specs[1].Prompt, "next question") {
		t.Fatalf("the queue did not continue: %d", e.f.count())
	}
	e.f.finish(1, runner.Outcome{Status: "done", Result: "ok"})
}

func TestCloseStartsNoMoreRuns(t *testing.T) {
	e := newEnv(t)
	e.m.Send("first", Page{})
	e.m.Send("queued", Page{})
	e.m.Close()
	// the shutdown kills the running run: its finish must not start the queued message
	e.f.finish(0, runner.Outcome{Status: "failed", Error: "killed"})
	if e.f.count() != 1 {
		t.Fatalf("a run started after Close: %d", e.f.count())
	}
	if e.m.Status().Working {
		t.Fatal("still working after Close")
	}
	if _, err := e.m.Send("late", Page{}); !errors.Is(err, ErrClosed) {
		t.Fatalf("send after close: %v", err)
	}
	if e.f.count() != 1 {
		t.Fatalf("starts = %d", e.f.count())
	}
}

// finish saves the session before it forgets the run: a message sent while the answer is being saved waits and
// its run resumes the new session.
func TestFinishSavesSessionBeforeDroppingTheRun(t *testing.T) {
	e := newEnv(t)
	e.m.Send("hi", Page{})
	var workingAtAnswer bool
	e.onPublish = func(ev Event) {
		if msg, ok := ev.Data.(store.AssistantMessage); ok && ev.Kind == "message" && msg.Role == "assistant" {
			e.onPublish = nil
			workingAtAnswer = e.m.Status().Working
			e.m.Send("follow-up", Page{}) // arrives before the run is dropped
		}
	}
	e.f.finish(0, runner.Outcome{Status: "done", Result: "ok", SessionID: "s-new"})
	if !workingAtAnswer {
		t.Fatal("the run was dropped before its answer and session were saved")
	}
	if e.f.count() != 2 {
		t.Fatalf("the follow-up did not start a run: %d", e.f.count())
	}
	args := strings.Join(e.f.specs[1].Args, " ")
	if !strings.Contains(args, "--resume s-new") || !strings.Contains(e.f.specs[1].Prompt, "follow-up") {
		t.Fatalf("the follow-up run: %s", args)
	}
}

// open_page and draft_bug_report act in the page that asked the run's question, not in a page whose message waits
func TestToolsActInTheRunsOwnPage(t *testing.T) {
	e := newEnv(t)
	e.m.Send("question from A", Page{ClientID: "tab-A"})
	b, c := e.caller(t)
	e.m.Send("question from B", Page{ClientID: "tab-B"}) // queued behind A's run
	ab := b.(mcp.AssistantBackend)
	if _, err := ab.AssistantTool(c, "open_page", map[string]any{"route": "#/p/3/hooks"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ab.AssistantTool(c, "draft_bug_report", map[string]any{"title": "x", "body": "y"}); err != nil {
		t.Fatal(err)
	}
	nav, bug := e.eventsOf("navigate"), e.eventsOf("bug_report")
	if len(nav) != 1 || nav[0].Data.(map[string]any)["clientId"] != "tab-A" {
		t.Fatalf("navigate: %+v", nav)
	}
	if len(bug) != 1 || bug[0].Data.(map[string]any)["clientId"] != "tab-A" {
		t.Fatalf("bug_report: %+v", bug)
	}
	// B's run then acts in B
	e.f.finish(0, runner.Outcome{Status: "done", Result: "ok"})
	b, c = e.caller(t)
	b.(mcp.AssistantBackend).AssistantTool(c, "open_page", map[string]any{"route": "#/p/3/hooks"})
	if nav = e.eventsOf("navigate"); len(nav) != 2 || nav[1].Data.(map[string]any)["clientId"] != "tab-B" {
		t.Fatalf("navigate: %+v", nav)
	}
}

func TestDeletedAccountIsAPlainMessage(t *testing.T) {
	e := newEnv(t)
	e.m.d.AccountEnv = func(id int64) ([]string, error) { // as in cmd/hobstack: the store's error, unwrapped
		a, err := e.st.Account(id)
		if err != nil {
			return nil, err
		}
		return a.Env(), nil
	}
	e.prefs.AccountID = 42
	e.m.Send("hi", Page{})
	msgs := e.messages(t)
	last := msgs[len(msgs)-1]
	want := "The Claude account chosen in Settings → Assistant was deleted; choose another: #/settings/assistant"
	if last.Role != "event" || last.Text != want || e.m.Status().Error != want {
		t.Fatalf("event: %+v, status %+v", last, e.m.Status())
	}
	if e.f.count() != 0 {
		t.Fatal("a run started")
	}
	// another account error keeps its own text
	e.m.d.AccountEnv = func(int64) ([]string, error) { return nil, errors.New("disk on fire") }
	e.m.Send("hi", Page{})
	msgs = e.messages(t)
	if last = msgs[len(msgs)-1]; !strings.Contains(last.Text, "cannot be used: disk on fire") {
		t.Fatalf("other error: %q", last.Text)
	}
}

func TestSettingsChangedPublishes(t *testing.T) {
	e := newEnv(t)
	e.prefs = appprefs.Assistant{Mode: "mixed", Hidden: true}
	e.m.SettingsChanged(e.prefs)
	set := e.eventsOf("settings")
	if len(set) != 1 || set[0].Data.(appprefs.Assistant).Mode != "mixed" || !set[0].Data.(appprefs.Assistant).Hidden {
		t.Fatalf("settings: %+v", set)
	}
	if st := e.eventsOf("status"); len(st) != 1 || st[0].Data.(Status).Mode != "mixed" {
		t.Fatalf("status: %+v", st)
	}
}

func TestContextLimitStartsFreshSession(t *testing.T) {
	e := newEnv(t)
	e.m.Send("first question", Page{})
	e.f.finish(0, runner.Outcome{Status: "done", Result: "first answer", SessionID: "s-1", ContextTokens: 160_000})
	st, _ := e.st.AssistantState()
	if st.SessionID != "" || st.ContextTokens != 0 {
		t.Fatalf("over the default 150K the session is dropped: %+v", st)
	}
	msgs := e.messages(t)
	if last := msgs[len(msgs)-1]; last.Role != "event" || !strings.Contains(last.Text, "Context reached 160K tokens") {
		t.Fatalf("event row: %+v", last)
	}
	if s := e.m.Status(); s.Context != 0 || s.ContextLimit != 150_000 {
		t.Fatalf("status: %+v", s)
	}

	// the next run is a fresh session with a short recap of the conversation
	e.m.Send("second question", Page{})
	spec := e.f.specs[1]
	if strings.Contains(strings.Join(spec.Args, " "), "--resume") {
		t.Fatalf("fresh session resumed: %v", spec.Args)
	}
	for _, want := range []string{"This is a fresh session", "- User: first question", "- You: first answer", "second question"} {
		if !strings.Contains(spec.Prompt, want) {
			t.Fatalf("turn lacks %q:\n%s", want, spec.Prompt)
		}
	}
	if strings.Contains(spec.Prompt, "- User: second question") {
		t.Fatalf("the message being answered is in the recap:\n%s", spec.Prompt)
	}

	// under the limit: the session is kept and resumed, no recap
	e.f.finish(1, runner.Outcome{Status: "done", Result: "second answer", SessionID: "s-2", ContextTokens: 12_000})
	if st, _ := e.st.AssistantState(); st.SessionID != "s-2" || st.ContextTokens != 12_000 {
		t.Fatalf("state under the limit: %+v", st)
	}
	if s := e.m.Status(); s.Context != 12_000 {
		t.Fatalf("status context: %+v", s)
	}
	e.m.Send("third", Page{})
	spec = e.f.specs[2]
	if !strings.Contains(strings.Join(spec.Args, " "), "--resume s-2") || strings.Contains(spec.Prompt, "fresh session") {
		t.Fatalf("resumed run: %v\n%s", spec.Args, spec.Prompt)
	}

	// "never" (-1): a big context keeps the session
	e.prefs.ContextLimit = -1
	e.f.finish(2, runner.Outcome{Status: "done", Result: "x", SessionID: "s-3", ContextTokens: 400_000})
	if st, _ := e.st.AssistantState(); st.SessionID != "s-3" || st.ContextTokens != 400_000 {
		t.Fatalf("never: %+v", st)
	}
}
