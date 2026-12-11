package codenotes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"hobstack/internal/mcp"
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
func (inner) Recall(mcp.Caller, string) (string, error) {
	return "recalled", nil
}

type env struct {
	m         *Manager
	f         *fakeStarter
	st        *store.Store
	p         store.Project
	folder    store.Folder
	published []int64
	timers    []func()
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := store.Project{Name: "Shop", Goal: "Sell things", Workdir: t.TempDir()}
	if _, err := st.CreateProject(&p); err != nil {
		t.Fatal(err)
	}
	folders, _ := st.ListFolders(p.ID)
	for _, f := range []string{"a.go", "b.go"} {
		if err := os.WriteFile(filepath.Join(folders[0].Path, f), []byte("package x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := &env{f: &fakeStarter{done: map[string]func(runner.Outcome){}}, st: st, p: p, folder: folders[0]}
	e.m = New(e.f, st, func(pid int64) { e.published = append(e.published, pid) }, "http://127.0.0.1:1", t.TempDir())
	e.m.after = func(_ time.Duration, fn func()) { e.timers = append(e.timers, fn) }
	return e
}

func (e *env) input() Input {
	return Input{ProjectID: e.p.ID, Name: e.p.Name, Goal: e.p.Goal, Folders: []store.Folder{e.folder, {ID: 900, ProjectID: e.p.ID, Name: "api", Path: "/srv/api"}}}
}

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
	if !ok || c.NotesRunID == "" || c.ProjectID != e.p.ID {
		t.Fatalf("unresolved token: %+v", c)
	}
	return b, c
}

func (e *env) start(t *testing.T) (mcp.Backend, mcp.Caller) {
	t.Helper()
	e.m.Start(e.input())
	return e.caller(t)
}

func TestStartBusy(t *testing.T) {
	e := newEnv(t)
	st, err := e.m.Start(e.input())
	if err != nil || !st.Running {
		t.Fatalf("start: %+v %v", st, err)
	}
	if _, err := e.m.Start(e.input()); err != ErrBusy {
		t.Fatalf("second start: %v", err)
	}
	if !e.m.Status(e.p.ID).Running {
		t.Fatal("not running")
	}
	e.f.finish(0, runner.Outcome{Status: "stopped"})
	if e.m.Status(e.p.ID).Running {
		t.Fatal("still running")
	}
	if _, err := (&Manager{}).Start(Input{}); err == nil {
		t.Fatal("no folder accepted")
	}
}

func TestArgsReadOnly(t *testing.T) {
	e := newEnv(t)
	e.m.Start(e.input())
	s := e.f.specs[0]
	args := strings.Join(s.Args, " ")
	for _, want := range []string{"--permission-mode dontAsk", "--strict-mcp-config", "--setting-sources user", "--add-dir /srv/api", "--model sonnet"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	i := slices.Index(s.Args, "--settings")
	var set struct {
		Permissions struct{ Allow, Deny []string } `json:"permissions"`
	}
	json.Unmarshal([]byte(s.Args[i+1]), &set)
	want := []string{"Read", "Glob", "Grep", "LS", "mcp__team__remember", "mcp__team__recall", "mcp__team__search_memory", "mcp__team__forget"}
	if !slices.Equal(set.Permissions.Allow, want) {
		t.Errorf("allow = %v", set.Permissions.Allow)
	}
	for _, d := range []string{"Write", "Edit", "Bash", "WebFetch"} {
		if !slices.Contains(set.Permissions.Deny, d) {
			t.Errorf("deny lacks %s", d)
		}
	}
}

func TestRememberForcedCode(t *testing.T) {
	e := newEnv(t)
	b, c := e.start(t)
	days := 5
	out, err := b.Remember(c, mcp.RememberInput{Key: "checkout.flow", Summary: "How checkout works", Text: "details",
		Kind: "rule", Paths: []string{"a.go", "b.go"}, ExpiresInDays: &days})
	if err != nil || !strings.Contains(out, "Saved code note") {
		t.Fatalf("remember: %q %v", out, err)
	}
	m, err := e.st.GetMemoryByKey(e.p.ID, "checkout.flow")
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != store.MemoryKindCode || m.AuthorName != Author || m.AuthorAgentID != 0 || len(m.Paths) != 2 || m.TTLDays != 0 {
		t.Fatalf("stored: %+v", m)
	}
	if _, err := b.Remember(c, mcp.RememberInput{Key: "x.y", Summary: "s"}); err == nil {
		t.Fatal("note without paths accepted")
	}
	if out, _ := b.Recall(c, "checkout.flow"); out != "recalled" {
		t.Fatalf("recall not delegated: %q", out)
	}
	// the same text again: a confirmation
	out, err = b.Remember(c, mcp.RememberInput{Key: "checkout.flow", Summary: "How checkout works", Text: "details", Paths: []string{"a.go", "b.go"}})
	if err != nil || !strings.Contains(out, "Confirmed") {
		t.Fatalf("confirm: %q %v", out, err)
	}
	// a caller that is not this run
	if _, err := b.Remember(mcp.Caller{ProjectID: e.p.ID, NotesRunID: "old"}, mcp.RememberInput{Key: "z.z", Summary: "s", Paths: []string{"a.go"}}); err == nil {
		t.Fatal("stale run accepted")
	}
}

func TestRememberRefusesRuleKeyAndLocked(t *testing.T) {
	e := newEnv(t)
	b, c := e.start(t)
	if _, _, _, err := e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "Use ISO", AuthorName: "You"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "x", Paths: []string{"a.go"}}); err == nil || !strings.Contains(err.Error(), "rule") {
		t.Fatalf("rule key: %v", err)
	}
	np := []store.NotePath{{Folder: e.folder.ID, Path: "a.go"}}
	m, _, _, err := e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.locked", Summary: "mine", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.LockMemory(m.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Remember(c, mcp.RememberInput{Key: "c.locked", Summary: "theirs", Paths: []string{"a.go"}}); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("locked: %v", err)
	}
	got, _ := e.st.GetMemoryByKey(e.p.ID, "c.locked")
	if got.Summary != "mine" {
		t.Fatalf("locked note changed: %+v", got)
	}
}

func TestForgetRefusesRules(t *testing.T) {
	e := newEnv(t)
	b, c := e.start(t)
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "Use ISO", AuthorName: "You"}, false)
	np := []store.NotePath{{Folder: e.folder.ID, Path: "a.go"}}
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.old", Summary: "old", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	lm, _, _, _ := e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.lock", Summary: "l", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	e.st.LockMemory(lm.ID, true)

	if _, err := b.Forget(c, "ui.dates", "gone"); err == nil || !strings.Contains(err.Error(), "rule") {
		t.Fatalf("rule: %v", err)
	}
	if _, err := b.Forget(c, "c.lock", "gone"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("locked: %v", err)
	}
	if _, err := b.Forget(c, "nope.x", "gone"); err == nil {
		t.Fatal("unknown key accepted")
	}
	if out, err := b.Forget(c, "c.old", "no longer true"); err != nil || !strings.Contains(out, "Forgot") {
		t.Fatalf("forget: %q %v", out, err)
	}
	if m, _ := e.st.GetMemoryByKey(e.p.ID, "c.old"); m.DeletedAt == nil {
		t.Fatal("not deleted")
	}
	if m, _ := e.st.GetMemoryByKey(e.p.ID, "ui.dates"); m.DeletedAt != nil {
		t.Fatal("rule deleted")
	}
}

func TestTimeoutKeepsNotesAndRecordsError(t *testing.T) {
	e := newEnv(t)
	b, c := e.start(t)
	if _, err := b.Remember(c, mcp.RememberInput{Key: "a.one", Summary: "s", Paths: []string{"a.go"}}); err != nil {
		t.Fatal(err)
	}
	if len(e.timers) != 1 {
		t.Fatalf("timers = %d", len(e.timers))
	}
	e.timers[0]()
	if len(e.f.stopped) != 1 {
		t.Fatalf("stopped = %v", e.f.stopped)
	}
	e.f.finish(0, runner.Outcome{Status: "stopped", CostUSD: 0.2})
	r, _ := e.st.GetNotesRun(e.p.ID)
	if r.LastError != "Mapping took too long (30 min). The notes saved so far stay; run it again to continue." || r.Added != 1 || r.CostUSD != 0.2 {
		t.Fatalf("run: %+v", r)
	}
	if _, err := e.st.GetMemoryByKey(e.p.ID, "a.one"); err != nil {
		t.Fatal("note lost")
	}
}

func TestFinishRecordsCounts(t *testing.T) {
	e := newEnv(t)
	np := []store.NotePath{{Folder: e.folder.ID, Path: "a.go"}}
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.upd", Summary: "old", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.same", Summary: "same", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.gone", Summary: "gone", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	b, c := e.start(t)
	p := []string{"a.go"}
	for _, in := range []mcp.RememberInput{
		{Key: "c.new", Summary: "new", Paths: p},
		{Key: "c.upd", Summary: "newer", Paths: p},
		{Key: "c.same", Summary: "same", Paths: p}, // confirmation: not counted
	} {
		if _, err := b.Remember(c, in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Forget(c, "c.gone", "r"); err != nil {
		t.Fatal(err)
	}
	if st := e.m.Status(e.p.ID); st.Added != 1 || st.Updated != 1 || st.Forgotten != 1 {
		t.Fatalf("status: %+v", st)
	}
	e.published = nil
	e.f.finish(0, runner.Outcome{Status: "done", CostUSD: 0.4})
	r, _ := e.st.GetNotesRun(e.p.ID)
	if r.Added != 1 || r.Updated != 1 || r.Forgotten != 1 || r.LastError != "" || r.Model != Model || r.CostUSD != 0.4 || r.RanAt == nil {
		t.Fatalf("run: %+v", r)
	}
	if len(e.published) == 0 {
		t.Fatal("nothing published")
	}
}

func TestFinishNothingSaved(t *testing.T) {
	e := newEnv(t)
	e.m.Start(e.input())
	e.f.finish(0, runner.Outcome{Status: "done"})
	r, _ := e.st.GetNotesRun(e.p.ID)
	if r.LastError != "The AI did not save any code note. Try again." {
		t.Fatalf("run: %+v", r)
	}
	// a project that already has code notes: confirming nothing new is fine
	np := []store.NotePath{{Folder: e.folder.ID, Path: "a.go"}}
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.one", Summary: "s", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	e.m.Start(e.input())
	e.f.finish(1, runner.Outcome{Status: "done"})
	if r, _ := e.st.GetNotesRun(e.p.ID); r.LastError != "" {
		t.Fatalf("run: %+v", r)
	}
	e.m.Start(e.input())
	e.f.finish(2, runner.Outcome{Status: "failed", Error: "boom"})
	if r, _ := e.st.GetNotesRun(e.p.ID); r.LastError != "boom" {
		t.Fatalf("run: %+v", r)
	}
}

func TestTurnListsNotesAndFolderPrefix(t *testing.T) {
	e := newEnv(t)
	np := []store.NotePath{{Folder: e.folder.ID, Path: "a.go"}, {Folder: e.folder.ID, Path: "b.go"}}
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "c.flow", Summary: "The flow", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	e.m.Start(e.input())
	turn := e.f.specs[0].Prompt
	for _, want := range []string{"Project: Shop", "Goal: Sell things", "- api: /srv/api", "Always write paths as <folder name>/<path>",
		"c.flow", "The flow", e.folder.Name + "/a.go"} {
		if !strings.Contains(turn, want) {
			t.Errorf("turn lacks %q:\n%s", want, turn)
		}
	}
	// one folder: no prefix rule
	in := e.input()
	in.Folders = in.Folders[:1]
	one := turnPrompt(in, nil, nil)
	if strings.Contains(one, "Always write paths") {
		t.Errorf("prefix rule with one folder:\n%s", one)
	}
	// stale note
	stale := map[int64]store.NoteStaleness{}
	list, _ := e.st.ListMemory(e.p.ID, false)
	stale[list[0].ID] = store.NoteStaleness{Tasks: []string{"T-3"}}
	if got := turnPrompt(e.input(), list, stale); !strings.Contains(got, "(possibly stale: T-3)") {
		t.Errorf("no stale mark:\n%s", got)
	}
}

// the turn lists the code areas with the notes that cover them and asks for every area to be covered
func TestTurnListsAreas(t *testing.T) {
	e := newEnv(t)
	np := []store.NotePath{{Folder: 900, Path: "app/Domains/Awb/Flow.php"}}
	e.st.SetMemory(e.p.ID, store.MemoryWrite{Key: "awb.flow", Summary: "AWB", Kind: store.MemoryKindCode, Paths: np, AuthorName: "You"}, false)
	in := e.input()
	in.Files = map[int64][]string{900: append(many("app/Domains/Awb", 30), many("app/Domains/Lockers", 8)...)}
	e.m.Start(in)
	turn := e.f.specs[0].Prompt
	for _, want := range []string{"Code areas", "- api/app/Domains/Awb (30 code files): awb.flow",
		"- api/app/Domains/Lockers (8 code files): not covered", "1 of 2 areas covered", "every area"} {
		if !strings.Contains(turn, want) {
			t.Errorf("turn lacks %q:\n%s", want, turn)
		}
	}
}
