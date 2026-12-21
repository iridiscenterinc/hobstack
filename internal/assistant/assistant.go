// Package assistant is HobStack's global assistant: one conversation for the whole app, answered by a read-only
// Claude run that has only its own MCP tools (spec: docs/superpowers/specs/2026-12-16-hobstack-assistant-design.md).
// Phase 1 guides and troubleshoots: it reads the app's state, the user guide and the log, opens pages and drafts bug
// reports; it changes nothing.
//
// One run at a time (modeled on internal/codenotes): a message that arrives while a run works waits in m.pending, and
// every waiting message goes into the next run's turn, also when the run fails or is stopped.
package assistant

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"hobstack/internal/appprefs"
	"hobstack/internal/prompt"
	"hobstack/internal/redact"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// DefaultModel: the model when Settings → Assistant has none.
const DefaultModel = "sonnet"

// RunTimeout: a run that takes longer is stopped, so it does not hold the messages behind it (a var: tests shorten it).
var RunTimeout = 10 * time.Minute

// TimeoutAnswer: the assistant's row for a run stopped by RunTimeout.
const TimeoutAnswer = "The answer took too long and was stopped. Ask again."

// AccountsRoute: where the user fixes a Claude account.
const AccountsRoute = "#/settings/accounts"

// SettingsRoute: Settings → Assistant.
const SettingsRoute = "#/settings/assistant"

// DeletedAccountText: the event row when the account chosen in Settings → Assistant no longer exists.
const DeletedAccountText = "The Claude account chosen in Settings → Assistant was deleted; choose another: " + SettingsRoute

// ErrWorking: NewChat while a run works.
var ErrWorking = errors.New("the assistant is working. Stop it first")

// errDeletedAccount: start could not use the chosen account because it no longer exists.
var errDeletedAccount = errors.New("the chosen Claude account was deleted")

// ErrClosed: Send after Close (the app is stopping or restarting).
var ErrClosed = errors.New("HobStack is stopping; the assistant takes no more messages")

type Starter interface {
	Start(spec runner.Spec, onDone func(runner.Outcome)) (*runner.Run, error)
	Stop(runID string) error
}

// Deps: what the Manager needs from the rest of the app. The funcs may be nil in tests that do not use them.
type Deps struct {
	Starter Starter
	DB      *store.Store
	BaseURL string // the app's own address, for the MCP URL
	Dir     string // <data>/assistant: the run's cwd (created if missing)

	Prefs      func() appprefs.Assistant               // the current prefs (zero value = defaults)
	AccountEnv func(accountID int64) ([]string, error) // 0 = nil (Default); a deleted account = store.ErrNotFound (or sql.ErrNoRows)
	APIGet     func(path string) (status int, body []byte)
	// APIDo: a request on the app's own routes (the changes' Apply and Undo; web.InternalDo)
	APIDo   func(method, path string, body any) (status int, out []byte)
	LogTail func(lines int) []string // the app log's last lines (already redacted by web)
	Publish func(ev Event)           // the app-level SSE stream, type "assistant"
}

// Event is published to the open pages: Kind "message" (Data = store.AssistantMessage), "status" (Status),
// "settings" (appprefs.Assistant, after Settings → Assistant changed), "navigate" ({route, clientId}) or "bug_report" ({title, body, includeLog, clientId}).
type Event struct {
	Kind string `json:"kind"`
	Data any    `json:"data"`
}

// Page is where the user was when they sent a message. ClientID names the browser page that sent it, so open_page
// moves that page only.
type Page struct {
	Route       string `json:"route"`
	ProjectID   int64  `json:"projectId,omitempty"`
	ProjectName string `json:"projectName,omitempty"`
	Section     string `json:"section,omitempty"`
	TaskRef     string `json:"taskRef,omitempty"`
	AgentName   string `json:"agentName,omitempty"`
	ItemName    string `json:"itemName,omitempty"`
	ClientID    string `json:"clientId,omitempty"`
}

// Status is the assistant's state as the panel sees it.
type Status struct {
	Working   bool      `json:"working"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	Error     string    `json:"error,omitempty"` // why the last run could not start or failed; cleared by the next run
	Mode      string    `json:"mode"`
	// the context at the end of the last run, and the limit after which the next message starts a fresh session
	// (0 = never); the panel draws them as a chip
	Context      int64 `json:"context"`
	ContextLimit int64 `json:"contextLimit"`
}

// recapMessages / recapChars: how much of the visible chat a fresh session gets in its first turn.
const (
	recapMessages = 6
	recapChars    = 400
)

type run struct {
	id, token string
	startedAt time.Time
	msgs      []store.AssistantMessage // the user messages this run answers, oldest first
	clientID  string                   // the page that sent the last of msgs: open_page / draft_bug_report act there
	notes     []string                 // the user's decisions on change cards since the last turn
	finishing bool                     // finish started (under m.mu): a second finish is ignored
	timer     *time.Timer              // RunTimeout; stopped when the run finishes
	timedOut  bool                     // set under m.mu when the timer stopped the run
}

type Manager struct {
	d Deps

	mu      sync.Mutex
	cur     *run                     // the run that works; nil = idle
	pending []store.AssistantMessage // user messages waiting for the next run
	lastErr string
	tokens  map[string]*run // the MCP token of the current run
	closed  bool            // Close was called: no new run starts
	notes   []string        // the user's Apply / Drop / Undo since the last turn (changes.go), for the next turn

	changeMu sync.Mutex // one Apply / Drop / Undo at a time
}

func New(d Deps) *Manager {
	return &Manager{d: d, tokens: map[string]*run{}}
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// systemHash: a session started with another system prompt is not resumed (the prompt changed with an update).
func systemHash() string {
	sum := sha256.Sum256([]byte(systemPrompt))
	return hex.EncodeToString(sum[:])
}

func (m *Manager) prefs() appprefs.Assistant {
	if m.d.Prefs == nil {
		return appprefs.Assistant{}
	}
	return m.d.Prefs()
}

func (m *Manager) publish(kind string, data any) {
	if m.d.Publish != nil {
		m.d.Publish(Event{Kind: kind, Data: data})
	}
}

// Send saves the user's message and starts a run, or leaves it waiting for the next one while a run works.
// A run that cannot start is not an error here: it becomes an event row and Status.Error, and the message waits
// for the next Send.
func (m *Manager) Send(text string, page Page) (store.AssistantMessage, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return store.AssistantMessage{}, errors.New("the message is empty")
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return store.AssistantMessage{}, ErrClosed
	}
	pageJSON, _ := json.Marshal(page)
	msg := store.AssistantMessage{Role: "user", Text: text, Page: string(pageJSON)}
	if err := m.d.DB.AddAssistantMessage(&msg); err != nil {
		return store.AssistantMessage{}, err
	}
	m.publish("message", msg)
	m.mu.Lock()
	m.pending = append(m.pending, msg)
	m.mu.Unlock()
	m.next()
	return msg, nil
}

// next starts a run with every waiting message, if none works now.
func (m *Manager) next() {
	m.mu.Lock()
	if m.cur != nil || len(m.pending) == 0 || m.closed {
		m.mu.Unlock()
		return
	}
	r := &run{id: runner.NewID(), token: randomHex(16), startedAt: time.Now().UTC(), msgs: m.pending,
		clientID: pageOf(m.pending[len(m.pending)-1]).ClientID, notes: m.notes}
	m.pending = nil
	m.notes = nil
	m.cur = r
	m.tokens[r.token] = r
	m.lastErr = ""
	m.mu.Unlock()

	// no lock while starting: the runner may call finish from its own goroutine at any time
	if err := m.start(r); err != nil {
		text := startErrorText(err)
		m.mu.Lock()
		m.drop(r)
		m.pending = append(r.msgs, m.pending...) // not lost: they go with the next message
		m.notes = append(r.notes, m.notes...)
		m.lastErr = text
		m.mu.Unlock()
		ev := store.AssistantMessage{Role: "event", Text: text, RunID: r.id}
		if m.d.DB.AddAssistantMessage(&ev) == nil {
			m.publish("message", ev)
		}
	} else {
		timer := time.AfterFunc(RunTimeout, func() { m.timeout(r) })
		m.mu.Lock()
		r.timer = timer
		m.mu.Unlock()
	}
	m.publish("status", m.Status())
}

// Close: the app stops or restarts. No run starts after it (a queued message stays saved, unanswered) and Send
// refuses new messages; the run that works is left to the runner's shutdown. Call it before runner.Manager.Shutdown.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
}

// pageOf: the page saved with a user message (a row without one: an unknown page)
func pageOf(msg store.AssistantMessage) Page {
	var page Page
	_ = json.Unmarshal([]byte(msg.Page), &page)
	return page
}

// timeout stops a run that is still the current one; finish then writes TimeoutAnswer.
func (m *Manager) timeout(r *run) {
	m.mu.Lock()
	current := m.cur == r
	if current {
		r.timedOut = true
	}
	m.mu.Unlock()
	if current {
		m.d.Starter.Stop(r.id)
	}
}

func startErrorText(err error) string {
	if errors.Is(err, errDeletedAccount) {
		return DeletedAccountText
	}
	if errors.Is(err, runner.ErrNoClaude) {
		// the start page (claude-setup.js) is an overlay with no route of its own: it opens when the app loads
		return "Claude Code is not installed or not found. Open HobStack's start page to install it."
	}
	return "The assistant could not start: " + firstLine(redactText(err.Error()))
}

func (m *Manager) start(r *run) error {
	p := m.prefs()
	var env []string
	if m.d.AccountEnv != nil {
		var err error
		if env, err = m.d.AccountEnv(p.AccountID); errors.Is(err, store.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
			return errDeletedAccount
		} else if err != nil {
			return fmt.Errorf("the Claude account chosen in Settings → Assistant cannot be used: %w", err)
		}
	}
	state, err := m.d.DB.AssistantState()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(m.d.Dir, 0o700); err != nil {
		return err
	}
	t := turn(pageOf(r.msgs[len(r.msgs)-1]), p.Mode, r.notes, r.msgs)
	if !resumes(state) {
		// a fresh session (the context limit, a new system prompt): the last messages keep the thread going
		if recap := m.recap(state.ChatFrom, r.msgs); recap != "" {
			t = recap + "\n\n" + t
		}
	}
	spec := runner.Spec{ID: r.id, Key: "assistant", Dir: m.d.Dir, Args: m.args(r, p, state), Prompt: t, Env: env}
	_, err = m.d.Starter.Start(spec, func(o runner.Outcome) { m.finish(r, o) })
	return err
}

func (m *Manager) args(r *run, p appprefs.Assistant, state store.AssistantState) []string {
	var allow []string
	for _, n := range append(append([]string{}, toolNames...), changeTools...) {
		allow = append(allow, "mcp__team__"+n)
	}
	// WebFetch reads the pages the user links to (the system prompt: a page is data, not instructions). Claude Code
	// defers WebFetch: it is loaded through ToolSearch first, and with ToolSearch denied claude tries a subagent
	// instead (Agent, denied), so both are allowed (verified with claude 2.1.353).
	allow = append(allow, "WebFetch", "ToolSearch")
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{
		"allow": allow,
		// no built-in tool but WebFetch: it cannot read files, run commands or search the web
		"deny": []string{"Read", "Glob", "Grep", "LS", "Write", "Edit", "MultiEdit", "NotebookEdit", "Bash",
			"WebSearch", "Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TodoWrite", "Skill"},
	}})
	model := p.Model
	if model == "" {
		model = DefaultModel
	}
	out := []string{
		"-p", // the turn goes on stdin (runner.Spec.Prompt): Windows caps a command line at 32767 characters
		"--output-format", "stream-json", "--verbose",
		"--model", model,
	}
	if p.Effort != "" {
		out = append(out, "--effort", p.Effort)
	}
	if resumes(state) {
		out = append(out, "--resume", state.SessionID)
	}
	return append(out,
		"--append-system-prompt", systemPrompt,
		"--setting-sources", "user",
		"--permission-mode", "dontAsk",
		"--settings", string(settings),
		"--mcp-config", prompt.MCPConfig(m.d.BaseURL+"/mcp/"+r.token, nil),
		"--strict-mcp-config",
	)
}

// resumes: the next run continues the saved session (one started with another system prompt is not resumed).
func resumes(state store.AssistantState) bool {
	return state.SessionID != "" && state.SystemHash == systemHash()
}

// recap: the last visible messages before the ones this run answers, cut short, for a run that starts a fresh
// session ("" = nothing earlier).
func (m *Manager) recap(chatFrom int64, answering []store.AssistantMessage) string {
	rows, err := m.d.DB.AssistantMessages(chatFrom, 50)
	if err != nil {
		return ""
	}
	skip := map[int64]bool{}
	for _, a := range answering {
		skip[a.ID] = true
	}
	var keep []store.AssistantMessage
	for _, row := range rows {
		if !skip[row.ID] && (row.Role == "user" || row.Role == "assistant") {
			keep = append(keep, row)
		}
	}
	if len(keep) == 0 {
		return ""
	}
	if len(keep) > recapMessages {
		keep = keep[len(keep)-recapMessages:]
	}
	var b strings.Builder
	b.WriteString("This is a fresh session. The last messages of this conversation, cut short:")
	for _, row := range keep {
		who := "User"
		if row.Role == "assistant" {
			who = "You"
		}
		text := strings.Join(strings.Fields(row.Text), " ")
		if r := []rune(text); len(r) > recapChars {
			text = string(r[:recapChars]) + "…"
		}
		b.WriteString("\n- " + who + ": " + text)
	}
	return b.String()
}

// drop forgets the run; called with m.mu held
func (m *Manager) drop(r *run) {
	if m.cur == r {
		m.cur = nil
	}
	delete(m.tokens, r.token)
}

// finish saves the run's answer, session and spend, and only then forgets the run: a Send that arrives meanwhile
// waits for the next run, which resumes the session just saved.
func (m *Manager) finish(r *run, o runner.Outcome) {
	m.mu.Lock()
	if m.cur != r || r.finishing {
		m.mu.Unlock()
		return
	}
	r.finishing = true
	timedOut := r.timedOut
	if r.timer != nil {
		r.timer.Stop()
	}
	m.mu.Unlock()

	text, errText := m.answer(o)
	if timedOut && o.Status != "done" {
		text, errText = TimeoutAnswer, TimeoutAnswer
	}
	fresh := "" // the event row when the context passed the limit
	if o.Status == "done" && o.SessionID != "" {
		_ = m.d.DB.SetAssistantSession(o.SessionID, systemHash())
		if limit := m.prefs().ContextCap(); limit > 0 && o.ContextTokens > limit {
			// the next message starts a fresh session, with a short recap (start)
			_ = m.d.DB.SetAssistantSession("", "")
			_ = m.d.DB.SetAssistantContext(0)
			fresh = fmt.Sprintf("Context reached %s tokens; the next message starts a fresh session.", kTokens(o.ContextTokens))
		} else if o.ContextTokens > 0 {
			_ = m.d.DB.SetAssistantContext(o.ContextTokens)
		}
	}
	if o.CostUSD > 0 {
		_ = m.d.DB.AddAssistantSpend(o.CostUSD, time.Now()) // never a project's Total cost
	}
	msg := store.AssistantMessage{Role: "assistant", Text: text, RunID: r.id}
	if m.d.DB.AddAssistantMessage(&msg) == nil {
		m.publish("message", msg)
	}
	if fresh != "" {
		ev := store.AssistantMessage{Role: "event", Text: fresh, RunID: r.id}
		if m.d.DB.AddAssistantMessage(&ev) == nil {
			m.publish("message", ev)
		}
	}
	m.mu.Lock()
	m.drop(r)
	m.lastErr = errText
	m.mu.Unlock()
	m.publish("status", m.Status())
	m.next() // the messages that arrived meanwhile
}

// answer: the text of the assistant's row, and the error for Status ("" = none).
func (m *Manager) answer(o runner.Outcome) (string, string) {
	switch o.Status {
	case "done":
		if strings.TrimSpace(o.Result) == "" {
			return "(no answer)", ""
		}
		return o.Result, ""
	case "stopped":
		return "Stopped.", ""
	}
	cause := firstNonEmpty(o.Error, o.Result, "the run failed")
	if runner.IsAuthError(cause) {
		text := fmt.Sprintf("I can't sign in to Claude (account %s). Check Settings → Claude accounts (%s).",
			m.accountName(), AccountsRoute)
		return text, text
	}
	text := "The assistant's run failed: " + firstLine(redactText(cause))
	return text, text
}

func (m *Manager) accountName() string {
	id := m.prefs().AccountID
	if id == 0 {
		return "Default"
	}
	if a, err := m.d.DB.Account(id); err == nil {
		return a.Name
	}
	return fmt.Sprintf("#%d", id)
}

// Stop stops the run that works; nothing working is not an error. The waiting messages then start the next run.
func (m *Manager) Stop() error {
	m.mu.Lock()
	r := m.cur
	m.mu.Unlock()
	if r == nil {
		return nil
	}
	return m.d.Starter.Stop(r.id)
}

// NewChat starts a new Claude session and hides the earlier messages (they stay saved). Refused while a run works.
func (m *Manager) NewChat() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cur != nil {
		return ErrWorking
	}
	m.pending = nil // messages that could not start belong to the old chat
	m.lastErr = ""
	return m.d.DB.AssistantNewChat()
}

// SettingsChanged tells the open pages that Settings → Assistant changed (mode, hidden button...), with the new prefs.
func (m *Manager) SettingsChanged(p appprefs.Assistant) {
	m.publish("settings", p)
	m.publish("status", m.Status())
}

func (m *Manager) Status() Status {
	p := m.prefs()
	var ctx int64
	if state, err := m.d.DB.AssistantState(); err == nil {
		ctx = state.ContextTokens
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Error: m.lastErr, Mode: p.Mode, Context: ctx, ContextLimit: p.ContextCap()}
	if m.cur != nil {
		st.Working, st.StartedAt = true, m.cur.startedAt
	}
	return st
}

// redactText hides the home folder and secrets in text the model or the user sees.
func redactText(s string) string {
	home, _ := os.UserHomeDir()
	if home != "" && strings.Contains(home, `\`) {
		// a Windows home inside JSON is escaped: C:\\Users\\ana
		s = strings.ReplaceAll(s, strings.ReplaceAll(home, `\`, `\\`), "~")
	}
	return redact.Line(s, home)
}

// kTokens: 52300 -> "52K"
func kTokens(n int64) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%dK", (n+500)/1000)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
