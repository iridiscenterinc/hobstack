package team

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

func TestRememberDefaultsToRunTask(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Dates", f.rook, store.StatusInProgress)
	events, cancel := f.tm.hub.Subscribe(f.p.ID)
	defer cancel()
	text, err := f.tm.Remember(f.workerCaller(f.rook, task.ID), mcp.RememberInput{Key: "UI Dates", Summary: "show dates as DD.MM.YYYY"})
	if err != nil || text != "Saved ui-dates." {
		t.Fatalf("%q %v", text, err)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "ui-dates")
	if m.TaskID != task.ID || m.AuthorName != "Rook" || m.AuthorAgentID != f.rook.ID {
		t.Fatalf("%+v", m)
	}
	evs, _ := f.st.ListTaskEvents(task.ID)
	last := evs[len(evs)-1]
	// non-empty Body: the step also appears in Conversation, not only in Activity
	if last.Kind != "memory" || last.Text != "Rook saved memory ui-dates: show dates as DD.MM.YYYY" || last.Body == "" {
		t.Fatalf("%+v", last)
	}
	types := map[string]bool{}
	for len(events) > 0 {
		var ev struct{ Type string }
		json.Unmarshal(<-events, &ev)
		types[ev.Type] = true
	}
	if !types["memory"] || !types["task"] {
		t.Fatalf("events: %v", types)
	}
	if _, err := f.tm.Forget(f.workerCaller(f.rook, task.ID), "ui-dates", "we use ISO now"); err != nil {
		t.Fatal(err)
	}
	evs, _ = f.st.ListTaskEvents(task.ID)
	if last := evs[len(evs)-1]; last.Kind != "memory" || last.Text != "Rook forgot memory ui-dates: we use ISO now" {
		t.Fatalf("forget event: %+v", last)
	}
}

func TestRememberExplicitTask(t *testing.T) {
	f := setup(t)
	f.task(t, "One", f.rook, store.StatusDone)
	two := f.task(t, "Two", f.rook, store.StatusDone)
	c := f.workerCaller(f.rook, 0)
	if _, err := f.tm.Remember(c, mcp.RememberInput{Key: "a.b", Summary: "x", Task: two.Ref()}); err != nil {
		t.Fatal(err)
	}
	if m, _ := f.st.GetMemoryByKey(f.p.ID, "a.b"); m.TaskID != two.ID {
		t.Fatalf("%+v", m)
	}
	if _, err := f.tm.Remember(c, mcp.RememberInput{Key: "a.c", Summary: "x", Task: "T-99"}); err == nil || !strings.Contains(err.Error(), "T-99 does not exist") {
		t.Fatalf("%v", err)
	}
}

func TestRememberLockedRefused(t *testing.T) {
	f := setup(t)
	m, _ := f.st.CreateMemory(f.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "a", AuthorName: "You"}, true)
	c := f.workerCaller(f.rook, 0)
	_, err := f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "b"})
	if err == nil || err.Error() != "ui.dates is locked by the user. If it is wrong, tell the user (ask_user or your report)." {
		t.Fatalf("%v", err)
	}
	if _, err := f.tm.Forget(c, "ui.dates", "old"); err == nil || !strings.Contains(err.Error(), "locked by the user") {
		t.Fatalf("%v", err)
	}
	if got, _ := f.st.GetMemory(m.ID); got.Summary != "a" || got.DeletedAt != nil {
		t.Fatalf("%+v", got)
	}
}

func TestRememberRevivesUserDeleted(t *testing.T) {
	f := setup(t)
	m, _ := f.st.CreateMemory(f.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "a", AuthorName: "You"}, false)
	f.st.ForgetMemory(m.ID, store.MemoryWrite{AuthorName: "You"}, "we use ISO now", true)
	text, err := f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "ui.dates", Summary: "b"})
	if err != nil || !strings.Contains(text, "was deleted by You on") || !strings.Contains(text, "we use ISO now") {
		t.Fatalf("%q %v", text, err)
	}
}

func TestRememberUpdateReply(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "old"})
	if text, _ := f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "new"}); text != "Updated ui.dates (was: old)." {
		t.Fatalf("%q", text)
	}
	if text, _ := f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "new"}); text != "ui.dates is already saved with this text." {
		t.Fatalf("%q", text)
	}
}

func TestRecall(t *testing.T) {
	f := setup(t)
	task := f.task(t, "Dates", f.rook, store.StatusInProgress)
	c := f.workerCaller(f.rook, task.ID)
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "DD.MM.YYYY", Text: "Everywhere, also in exports."})
	text, err := f.tm.Recall(c, "ui.dates")
	for _, want := range []string{"ui.dates: DD.MM.YYYY", "Everywhere, also in exports.", "Saved by Rook", task.Ref()} {
		if err != nil || !strings.Contains(text, want) {
			t.Fatalf("missing %q in %q (%v)", want, text, err)
		}
	}
	f.tm.Forget(c, "ui.dates", "replaced by ISO")
	if text, _ := f.tm.Recall(c, "ui.dates"); !strings.Contains(text, "was forgotten by Rook on") || !strings.Contains(text, "replaced by ISO") {
		t.Fatalf("%q", text)
	}
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.times", Summary: "24h"})
	if text, _ := f.tm.Recall(c, "ui.time"); text != "No memory ui.time. Closest keys: ui.times" {
		t.Fatalf("%q", text)
	}
}

func TestSearchAndForgetTools(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "DD.MM.YYYY"})
	f.tm.Remember(c, mcp.RememberInput{Key: "api.auth", Summary: "tokens in Redis"})
	if text, _ := f.tm.SearchMemory(c, "redis"); text != "- api.auth: tokens in Redis" {
		t.Fatalf("%q", text)
	}
	if text, _ := f.tm.SearchMemory(c, "nothing"); text != "No memory matches \"nothing\". Explore the code; if you learn how it works, save a code note." {
		t.Fatalf("%q", text)
	}
	if text, err := f.tm.Forget(c, "ui.dates", "wrong"); err != nil || text != "Forgot ui.dates." {
		t.Fatalf("%q %v", text, err)
	}
	if _, err := f.tm.Forget(c, "ui.nope", ""); err == nil {
		t.Fatal("forgot an unknown key")
	}
}

func TestRunTurnHasMemoryIndex(t *testing.T) {
	f := setup(t)
	// without memory: no block
	if _, err := f.tm.UserMessage(f.lead.ID, "hello", nil); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	if p := f.fs.last(t, f.lead).Prompt; strings.Contains(p, "Project memory") {
		t.Fatalf("empty memory in turn: %s", p)
	}
	f.st.CreateMemory(f.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "DD.MM.YYYY", AuthorName: "You"}, false)
	f.task(t, "Dates", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	if p := f.fs.last(t, f.rook).Prompt; !strings.Contains(p, "mcp__team__recall):\n- ui.dates: DD.MM.YYYY (You)") {
		t.Fatalf("task turn: %s", p)
	}
	// brainstorming: the index without recall (the run has no memory tools)
	tp := topicWith(t, f, f.vera)
	spec := startCard(t, f, f.vera, roundFor(t, f, tp, f.vera))
	if !strings.Contains(spec.Prompt, "Project memory (decisions and facts saved by the team):\n- ui.dates") ||
		strings.Contains(spec.Prompt, "mcp__team__recall") {
		t.Fatalf("brainstorm turn: %s", spec.Prompt)
	}
}

func intp(n int) *int { return &n }

func TestRememberWithTTL(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	if _, err := f.tm.Remember(c, mcp.RememberInput{Key: "wip.branch", Summary: "on feature-x", ExpiresInDays: intp(7)}); err != nil {
		t.Fatal(err)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "wip.branch")
	if m.TTLDays != 7 || m.ExpiresAt == nil {
		t.Fatalf("%+v", m)
	}
	if _, err := f.tm.Remember(c, mcp.RememberInput{Key: "wip.branch", Summary: "on feature-x", ExpiresInDays: intp(0)}); err != nil {
		t.Fatal(err)
	}
	m, _ = f.st.GetMemoryByKey(f.p.ID, "wip.branch")
	if m.TTLDays != 0 || m.ExpiresAt != nil {
		t.Fatalf("0 should make it permanent: %+v", m)
	}
	if _, err := f.tm.Remember(c, mcp.RememberInput{Key: "wip.x", Summary: "x", ExpiresInDays: intp(91)}); err == nil {
		t.Fatal("91 days accepted")
	}
}

func TestRecallRenews(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, mcp.RememberInput{Key: "wip.branch", Summary: "on feature-x", ExpiresInDays: intp(7)})
	before, _ := f.st.GetMemoryByKey(f.p.ID, "wip.branch")
	later := time.Now().Add(3 * 24 * time.Hour)
	f.tm.now = func() time.Time { return later }
	if _, err := f.tm.Recall(c, "wip.branch"); err != nil {
		t.Fatal(err)
	}
	after, _ := f.st.GetMemoryByKey(f.p.ID, "wip.branch")
	if !after.ExpiresAt.After(*before.ExpiresAt) {
		t.Fatalf("not renewed: %v -> %v", before.ExpiresAt, after.ExpiresAt)
	}
}

func TestRecallExpired(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, mcp.RememberInput{Key: "wip.branch", Summary: "on feature-x", ExpiresInDays: intp(1)})
	m, _ := f.st.GetMemoryByKey(f.p.ID, "wip.branch")
	// expired, but not yet swept: the date comes from ExpiresAt
	f.tm.now = func() time.Time { return m.ExpiresAt.Add(time.Hour) }
	want := "wip.branch expired on " + m.ExpiresAt.Local().Format(memoryDate) + "."
	if text, err := f.tm.Recall(c, "wip.branch"); err != nil || text != want {
		t.Fatalf("unswept: %q %v", text, err)
	}
	// swept: the date comes from the last "expired" forget version
	f.tm.expireMemory(f.tm.now())
	if text, err := f.tm.Recall(c, "wip.branch"); err != nil || !strings.HasPrefix(text, "wip.branch expired on ") || !strings.HasSuffix(text, ".") || strings.Contains(text, "forgotten") {
		t.Fatalf("swept: %q %v", text, err)
	}
	// an ordinary delete keeps today's message
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "x"})
	f.tm.Forget(c, "ui.dates", "wrong")
	if text, _ := f.tm.Recall(c, "ui.dates"); !strings.Contains(text, "was forgotten") {
		t.Fatalf("%q", text)
	}
}

func TestTickExpiresMemory(t *testing.T) {
	f := setup(t)
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, mcp.RememberInput{Key: "wip.branch", Summary: "on feature-x", ExpiresInDays: intp(1)})
	events, cancel := f.tm.hub.Subscribe(f.p.ID)
	defer cancel()
	f.tm.expireMemory(time.Now().Add(48 * time.Hour))
	got := false
	for len(events) > 0 {
		var ev struct{ Type string }
		json.Unmarshal(<-events, &ev)
		got = got || ev.Type == "memory"
	}
	if !got {
		t.Fatal("no memory event")
	}
	if list, _ := f.st.ListMemory(f.p.ID, false); len(list) != 0 {
		t.Fatalf("%+v", list)
	}
}

// ---- code notes ----

// codeFile writes a file in the project's folder and returns the fixture.
func codeFile(t *testing.T, f *fixture, rel string) {
	t.Helper()
	p := filepath.Join(f.p.Workdir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func codeIn(summary string, paths ...string) mcp.RememberInput {
	return mcp.RememberInput{Key: "web.checkout", Summary: summary, Kind: "code", Paths: paths}
}

func TestRememberCodeNote(t *testing.T) {
	f := setup(t)
	codeFile(t, f, "src/cart.go")
	text, err := f.tm.Remember(f.workerCaller(f.rook, 0), codeIn("cart totals", "src/cart.go", "src"))
	if err != nil || text != "Saved code note web.checkout (2 paths)." {
		t.Fatalf("%q %v", text, err)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "web.checkout")
	folders, _ := f.st.ListFolders(f.p.ID)
	if m.Kind != store.MemoryKindCode || len(m.Paths) != 2 || m.Paths[0] != (store.NotePath{Folder: folders[0].ID, Path: "src/cart.go"}) {
		t.Fatalf("%+v", m)
	}
}

func TestRememberCodeNoteMissingPath(t *testing.T) {
	f := setup(t)
	_, err := f.tm.Remember(f.workerCaller(f.rook, 0), codeIn("cart totals", "src/nope.go"))
	if err == nil || !strings.Contains(err.Error(), "src/nope.go") {
		t.Fatalf("%v", err)
	}
	if _, err := f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "a.b", Summary: "x", Kind: "code"}); err == nil {
		t.Fatal("code note without paths accepted")
	}
	if _, err := f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "a.b", Summary: "x", Kind: "weird"}); err == nil {
		t.Fatal("unknown kind accepted")
	}
}

func TestRememberConfirm(t *testing.T) {
	f := setup(t)
	codeFile(t, f, "src/cart.go")
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, codeIn("cart totals", "src/cart.go"))
	text, err := f.tm.Remember(c, codeIn("cart totals", "src/cart.go"))
	if err != nil || text != "Confirmed web.checkout; it matches the code." {
		t.Fatalf("%q %v", text, err)
	}
	// omitted kind and paths on an existing code note: kept
	text, err = f.tm.Remember(c, mcp.RememberInput{Key: "web.checkout", Summary: "cart totals v2"})
	if err != nil || !strings.HasPrefix(text, "Updated web.checkout") {
		t.Fatalf("%q %v", text, err)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "web.checkout")
	if m.Kind != store.MemoryKindCode || len(m.Paths) != 1 {
		t.Fatalf("%+v", m)
	}
	// a stored path that went missing does not block a confirm
	os.Remove(filepath.Join(f.p.Workdir, "src", "cart.go"))
	if _, err := f.tm.Remember(c, codeIn("cart totals v2", "src/cart.go")); err != nil {
		t.Fatal(err)
	}
}

func TestRememberWithoutKindUnchanged(t *testing.T) {
	f := setup(t)
	text, err := f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "ui.dates", Summary: "b"})
	if err != nil || text != "Saved ui.dates." {
		t.Fatalf("%q %v", text, err)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "ui.dates")
	if m.Kind != store.MemoryKindRule {
		t.Fatalf("%+v", m)
	}
	// the other kind on the same key: a readable error
	codeFile(t, f, "a.go")
	_, err = f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "ui.dates", Summary: "b", Kind: "code", Paths: []string{"a.go"}})
	if err == nil || !strings.Contains(err.Error(), "ui.dates") {
		t.Fatalf("%v", err)
	}
}

func TestRecallCodeNoteStale(t *testing.T) {
	f := setup(t)
	codeFile(t, f, "src/cart.go")
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, codeIn("cart totals", "src/cart.go"))
	m, _ := f.st.GetMemoryByKey(f.p.ID, "web.checkout")
	out, err := f.tm.Recall(c, "web.checkout")
	if err != nil || !strings.Contains(out, "\nCovers: src/cart.go") || strings.Contains(out, "Possibly stale") {
		t.Fatalf("%q %v", out, err)
	}
	// a done task that changed the file after the note
	tk := f.task(t, "Change cart", f.rook, store.StatusDone)
	f.st.AddTaskEvent(&store.TaskEvent{TaskID: tk.ID, At: m.ConfirmedAt.Add(time.Hour), Kind: "accepted", Actor: "Lead"})
	f.st.AddTaskChanges([]store.TaskChange{{TaskID: tk.ID, RunID: "r", AgentID: &f.rook.ID, Kind: "edit", Tool: "Edit", Path: "src/cart.go"}})
	out, _ = f.tm.Recall(c, "web.checkout")
	want := "Possibly stale: files it covers changed in 1 tasks since " + m.ConfirmedAt.Local().Format(memoryDate) + " (" + tk.Ref() + "). Verify against the code before relying on it; then save it again unchanged (confirms it) or fix it."
	if !strings.Contains(out, "\n"+want) {
		t.Fatalf("%q", out)
	}
	os.Remove(filepath.Join(f.p.Workdir, "src", "cart.go"))
	out, _ = f.tm.Recall(c, "web.checkout")
	if !strings.Contains(out, "\nPath no longer exists: src/cart.go") {
		t.Fatalf("%q", out)
	}
}

func TestSearchMemoryTags(t *testing.T) {
	f := setup(t)
	codeFile(t, f, "src/cart.go")
	c := f.workerCaller(f.rook, 0)
	f.tm.Remember(c, codeIn("cart totals", "src/cart.go"))
	f.tm.Remember(c, mcp.RememberInput{Key: "ui.dates", Summary: "cart dates"})
	out, _ := f.tm.SearchMemory(c, "cart")
	if !strings.Contains(out, "- ui.dates: cart dates") || !strings.Contains(out, "- [code] web.checkout: cart totals\n") && !strings.HasSuffix(out, "- [code] web.checkout: cart totals") {
		t.Fatalf("%q", out)
	}
	m, _ := f.st.GetMemoryByKey(f.p.ID, "web.checkout")
	tk := f.task(t, "Change cart", f.rook, store.StatusDone)
	f.st.AddTaskEvent(&store.TaskEvent{TaskID: tk.ID, At: m.ConfirmedAt.Add(time.Hour), Kind: "accepted", Actor: "Lead"})
	f.st.AddTaskChanges([]store.TaskChange{{TaskID: tk.ID, RunID: "r", AgentID: &f.rook.ID, Kind: "edit", Tool: "Edit", Path: "src/cart.go"}})
	out, _ = f.tm.SearchMemory(c, "cart")
	if !strings.Contains(out, "- [code] web.checkout: cart totals (possibly stale)") {
		t.Fatalf("%q", out)
	}
	out, _ = f.tm.SearchMemory(c, "zzzzqq")
	if out != `No memory matches "zzzzqq". Explore the code; if you learn how it works, save a code note.` {
		t.Fatalf("%q", out)
	}
}

func TestRunTurnCodeNotes(t *testing.T) {
	f := setup(t)
	codeFile(t, f, "src/cart.go")
	f.tm.Remember(f.workerCaller(f.rook, 0), mcp.RememberInput{Key: "web.checkout", Summary: "checkout totals pricing", Kind: "code", Paths: []string{"src/cart.go"}})
	f.st.CreateMemory(f.p.ID, store.MemoryWrite{Key: "ui.dates", Summary: "DD.MM.YYYY", AuthorName: "You"}, false)
	// a chat run: only the areas line
	if _, err := f.tm.UserMessage(f.lead.ID, "hello", nil); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	p := f.fs.last(t, f.lead).Prompt
	if !strings.Contains(p, "Code notes (how the code works") || strings.Contains(p, "Code notes that may help") {
		t.Fatalf("chat turn: %s", p)
	}
	// a task run: the areas line and the task block
	task := store.Task{ProjectID: f.p.ID, Title: "Fix checkout totals pricing", AssigneeID: f.rook.ID, CreatorID: &f.lead.ID}
	if err := f.st.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	mustReconcile(t, f)
	p = f.fs.last(t, f.rook).Prompt
	if !strings.Contains(p, "Code notes (how the code works") || !strings.Contains(p, "Code notes that may help with this task") ||
		!strings.Contains(p, "- web.checkout: checkout totals pricing") {
		t.Fatalf("task turn: %s", p)
	}
	if strings.Contains(p, "- web.checkout: checkout totals pricing\n- ui.dates") || strings.Contains(p, "- web.checkout: checkout totals pricing (You)") {
		t.Fatalf("code note in the rules index: %s", p)
	}
	// brainstorming: neither
	tp := topicWith(t, f, f.vera)
	spec := startCard(t, f, f.vera, roundFor(t, f, tp, f.vera))
	if strings.Contains(spec.Prompt, "Code notes") {
		t.Fatalf("brainstorm turn: %s", spec.Prompt)
	}
}
