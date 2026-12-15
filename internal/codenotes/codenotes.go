// Package codenotes writes the project's code notes: a long, read-only Claude run that reads the code and saves
// notes into the project memory through the MCP tools remember / recall / search_memory / forget (spec:
// docs/superpowers/specs/2026-12-10-hobstack-code-notes-design.md, "Init run"). Modeled on internal/cartograph: the
// run's state lives in memory, the notes go straight to the database as they come.
package codenotes

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"hobstack/internal/mcp"
	"hobstack/internal/prompt"
	"hobstack/internal/runner"
	"hobstack/internal/store"
)

// Timeout: reading a whole codebase takes long; hitting it keeps the notes already saved.
const Timeout = 30 * time.Minute

// Model: the init run has no picker.
const Model = "sonnet"

// Author: the name on the notes the run saves (the versions record it).
const Author = "HobStack"

var ErrBusy = errors.New("the code is already being mapped for this project")

type Starter interface {
	Start(spec runner.Spec, onDone func(runner.Outcome)) (*runner.Run, error)
	Stop(runID string) error
}

type Input struct {
	ProjectID  int64
	Name, Goal string
	Folders    []store.Folder     // the first one is the home folder of the notes
	Env        []string           // the project's Claude account (nil = Default)
	Files      map[int64][]string // each folder's files (codefiles.List), split into the areas to cover
}

// Status is the state of the project's init run, as the UI sees it.
type Status struct {
	Running   bool      `json:"running"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	Added     int       `json:"added"`
	Updated   int       `json:"updated"`
	Forgotten int       `json:"forgotten"`
}

type run struct {
	projectID    int64
	runID, token string
	startedAt    time.Time
	added        int // new notes (or a deleted key written again)
	updated      int // notes whose content changed
	confirmed    int // notes saved again unchanged
	forgotten    int
	timedOut     bool
}

type Manager struct {
	starter  Starter
	db       *store.Store
	publish  func(projectID int64)
	baseURL  string
	tempRoot string
	// after: the clock (replaced in tests); starts fn after d
	after func(d time.Duration, fn func())

	write sync.Mutex // one note write at a time: read the key, then save it

	mu     sync.Mutex
	runs   map[int64]*run  // by project: only one run at a time
	tokens map[string]*run // the run's MCP token
}

// New: publish is called after every change of a project's memory (the SSE event "memory").
func New(st Starter, db *store.Store, publish func(projectID int64), baseURL, tempRoot string) *Manager {
	return &Manager{starter: st, db: db, publish: publish, baseURL: baseURL, tempRoot: tempRoot,
		after: func(d time.Duration, fn func()) { time.AfterFunc(d, fn) },
		runs:  map[int64]*run{}, tokens: map[string]*run{}}
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *Manager) Start(in Input) (Status, error) {
	if len(in.Folders) == 0 {
		return Status{}, errors.New("the project has no folder to read")
	}
	notes, err := m.db.ListMemory(in.ProjectID, false)
	if err != nil {
		return Status{}, err
	}
	stale, err := m.db.CodeNoteStaleness(in.ProjectID)
	if err != nil {
		return Status{}, err
	}

	m.mu.Lock()
	if _, busy := m.runs[in.ProjectID]; busy {
		m.mu.Unlock()
		return Status{}, ErrBusy
	}
	r := &run{projectID: in.ProjectID, runID: runner.NewID(), token: randomHex(16), startedAt: time.Now().UTC()}
	m.runs[in.ProjectID] = r
	m.tokens[r.token] = r
	st := m.snapshot(r)
	m.mu.Unlock()

	turn := turnPrompt(in, notes, stale)
	spec := runner.Spec{ID: r.runID, Key: fmt.Sprintf("notes-%d", in.ProjectID), Dir: in.Folders[0].Path,
		Args: m.args(r, in, turn), Prompt: turn, Env: in.Env}
	if _, err := m.starter.Start(spec, func(o runner.Outcome) { m.finish(r, o) }); err != nil {
		m.mu.Lock()
		m.drop(r)
		m.mu.Unlock()
		return Status{}, err
	}
	m.after(Timeout, func() {
		m.mu.Lock()
		running := m.runs[r.projectID] == r
		if running {
			r.timedOut = true
		}
		m.mu.Unlock()
		if running {
			m.starter.Stop(r.runID)
		}
	})
	m.publish(in.ProjectID)
	return st, nil
}

func (m *Manager) args(r *run, in Input, turn string) []string {
	settings, _ := json.Marshal(map[string]any{"permissions": map[string]any{
		"allow": []string{"Read", "Glob", "Grep", "LS",
			"mcp__team__remember", "mcp__team__recall", "mcp__team__search_memory", "mcp__team__forget"},
		"deny": []string{"Write", "Edit", "MultiEdit", "NotebookEdit", "Bash", "WebFetch", "WebSearch",
			"Agent", "TaskCreate", "TaskUpdate", "TaskList", "TaskGet", "TodoWrite"},
	}})
	out := []string{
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
	for _, f := range in.Folders[1:] {
		out = append(out, "--add-dir", f.Path) // the project's other folders, read-only
	}
	return out
}

// drop forgets the run; called with m.mu held
func (m *Manager) drop(r *run) {
	if m.runs[r.projectID] == r {
		delete(m.runs, r.projectID)
	}
	delete(m.tokens, r.token)
}

func (m *Manager) finish(r *run, o runner.Outcome) {
	m.mu.Lock()
	if m.runs[r.projectID] != r {
		m.mu.Unlock()
		return
	}
	m.drop(r)
	timedOut := r.timedOut
	added, updated, confirmed, forgotten := r.added, r.updated, r.confirmed, r.forgotten
	m.mu.Unlock()

	errMsg := ""
	switch {
	case timedOut:
		errMsg = "Mapping took too long (30 min). The notes saved so far stay; run it again to continue."
	case o.Status == "failed":
		errMsg = firstNonEmpty(o.Error, o.Result, "the run failed")
	case o.Status == "done" && added+updated+confirmed == 0 && !m.hasCodeNotes(r.projectID):
		errMsg = "The AI did not save any code note. Try again."
	}
	_ = m.db.RecordNotesRun(r.projectID, store.NotesRun{Model: Model, CostUSD: o.CostUSD, Added: added, Updated: updated,
		Forgotten: forgotten, LastError: errMsg}) // a deleted project: nothing to record
	m.publish(r.projectID)
}

func (m *Manager) hasCodeNotes(projectID int64) bool {
	list, err := m.db.ListMemory(projectID, false)
	if err != nil {
		return false
	}
	for _, n := range list {
		if n.Kind == store.MemoryKindCode {
			return true
		}
	}
	return false
}

// Status: the project's init run (Running false when none is running).
func (m *Manager) Status(projectID int64) Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r, ok := m.runs[projectID]; ok {
		return m.snapshot(r)
	}
	return Status{}
}

// snapshot: called with m.mu held
func (m *Manager) snapshot(r *run) Status {
	return Status{Running: true, StartedAt: r.startedAt, Added: r.added, Updated: r.updated, Forgotten: r.forgotten}
}

// Stop stops the project's run; nothing running is not an error.
func (m *Manager) Stop(projectID int64) error {
	m.mu.Lock()
	r, ok := m.runs[projectID]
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
		return mcp.Caller{ProjectID: r.projectID, NotesRunID: r.runID}, true
	}
	return b.Backend.Resolve(token)
}

// runOf: the running init run of the caller
func (b *backend) runOf(c mcp.Caller) (*run, error) {
	if c.NotesRunID == "" {
		return nil, errors.New("this tool is only for the code notes run")
	}
	b.m.mu.Lock()
	defer b.m.mu.Unlock()
	r, ok := b.m.runs[c.ProjectID]
	if !ok || r.runID != c.NotesRunID {
		return nil, errors.New("this run is no longer running")
	}
	return r, nil
}

// Recall and SearchMemory are not overridden: the inner backend (team) answers them for the run's project.
// A caller that is not the init run goes to the inner backend for the other tools too, so only the memory
// tools that write are checked here.

func (b *backend) Remember(c mcp.Caller, in mcp.RememberInput) (string, error) {
	if c.NotesRunID == "" {
		return b.Backend.Remember(c, in)
	}
	r, err := b.runOf(c)
	if err != nil {
		return "", err
	}
	b.m.write.Lock()
	defer b.m.write.Unlock()
	key, err := store.NormalizeMemoryKey(in.Key)
	if err != nil {
		return "", err
	}
	old, err := b.m.db.GetMemoryByKey(c.ProjectID, key)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	var keep []store.NotePath
	if err == nil && old.DeletedAt == nil {
		if old.Kind != store.MemoryKindCode {
			return "", fmt.Errorf("%s is a rule, not a code note; this run does not change rules. Use another key", key)
		}
		if old.Locked {
			return "", lockedErr(key)
		}
		keep = old.Paths
	}
	folders, err := b.m.db.ListFolders(c.ProjectID)
	if err != nil || len(folders) == 0 {
		return "", errors.New("the project has no folder")
	}
	permanent := 0 // code notes are permanent
	w := store.MemoryWrite{Key: key, Summary: in.Summary, Body: in.Text, AuthorName: Author, Kind: store.MemoryKindCode, TTLDays: &permanent}
	if in.Paths != nil {
		if w.Paths, err = b.m.db.ResolveNotePaths(c.ProjectID, folders[0], in.Paths, keep); err != nil {
			return "", memoryErr(key, err)
		}
	}
	m, prev, changed, err := b.m.db.SetMemory(c.ProjectID, w, false)
	if err != nil {
		return "", memoryErr(key, err)
	}
	b.m.publish(c.ProjectID)
	if !changed {
		b.m.mu.Lock()
		r.confirmed++
		b.m.mu.Unlock()
		return "Confirmed " + m.Key + "; it matches the code.", nil
	}
	b.m.mu.Lock()
	if prev == nil || prev.DeletedAt != nil {
		r.added++
	} else {
		r.updated++
	}
	b.m.mu.Unlock()
	saved := fmt.Sprintf("Saved code note %s (%d paths).", m.Key, len(m.Paths))
	if prev != nil && prev.DeletedAt == nil {
		saved = fmt.Sprintf("Updated %s (was: %s).", m.Key, prev.Summary)
	}
	return saved, nil
}

func (b *backend) Forget(c mcp.Caller, key, reason string) (string, error) {
	if c.NotesRunID == "" {
		return b.Backend.Forget(c, key, reason)
	}
	r, err := b.runOf(c)
	if err != nil {
		return "", err
	}
	b.m.write.Lock()
	defer b.m.write.Unlock()
	k, err := store.NormalizeMemoryKey(key)
	if err != nil {
		return "", err
	}
	m, err := b.m.db.GetMemoryByKey(c.ProjectID, k)
	if errors.Is(err, store.ErrNotFound) || (err == nil && m.DeletedAt != nil) {
		return "", fmt.Errorf("%s is not in the project memory", k)
	}
	if err != nil {
		return "", err
	}
	if m.Kind != store.MemoryKindCode {
		return "", fmt.Errorf("%s is a rule, not a code note; this run does not change rules", k)
	}
	if m.Locked {
		return "", lockedErr(k)
	}
	if err := b.m.db.ForgetMemory(m.ID, store.MemoryWrite{AuthorName: Author}, reason, false); err != nil {
		return "", memoryErr(k, err)
	}
	b.m.mu.Lock()
	r.forgotten++
	b.m.mu.Unlock()
	b.m.publish(c.ProjectID)
	return "Forgot " + k + ".", nil
}

func lockedErr(key string) error {
	return fmt.Errorf("%s is locked by the user; leave it as it is", key)
}

// memoryErr turns a store error into text the agent can act on.
func memoryErr(key string, err error) error {
	var kindErr store.MemoryKindError
	switch {
	case errors.Is(err, store.ErrMemoryLocked):
		return lockedErr(key)
	case errors.Is(err, store.ErrCodeNotesFull):
		return fmt.Errorf("the project has the maximum of %d code notes: update or forget old ones", store.MaxCodeNotes)
	case errors.As(err, &kindErr):
		return fmt.Errorf("%s is already a %s entry; use another key", kindErr.Key, kindErr.Existing)
	}
	return err
}

func firstNonEmpty(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
