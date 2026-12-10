package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestNormalizeMemoryKey(t *testing.T) {
	if k, err := NormalizeMemoryKey(" API Auth "); err != nil || k != "api-auth" {
		t.Fatalf("got %q, %v", k, err)
	}
	for _, bad := range []string{"", "-x", strings.Repeat("a", 61), "a/b"} {
		if _, err := NormalizeMemoryKey(bad); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func agentWrite(a Agent, key, summary, body string) MemoryWrite {
	return MemoryWrite{Key: key, Summary: summary, Body: body, AuthorAgentID: a.ID, AuthorName: a.Name}
}

func TestSetMemoryUpsertAndVersions(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	m1, prev, changed, err := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "DD.MM.YYYY", ""), false)
	if err != nil || prev != nil || !changed {
		t.Fatalf("first: %v %v %v", prev, changed, err)
	}
	m2, prev, changed, err := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "DD.MM.YYYY everywhere", "body"), false)
	if err != nil || !changed || prev == nil || prev.Summary != "DD.MM.YYYY" || m2.ID != m1.ID {
		t.Fatalf("second: %+v %v %v", prev, changed, err)
	}
	_, _, changed, err = s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "DD.MM.YYYY everywhere", "body"), false)
	if err != nil || changed {
		t.Fatalf("identical write: changed=%v err=%v", changed, err)
	}
	h, err := s.MemoryHistory(m1.ID)
	if err != nil || len(h) != 2 || h[0].Action != "set" || h[0].Summary != "DD.MM.YYYY everywhere" {
		t.Fatalf("history: %+v %v", h, err)
	}
}

func TestSetMemoryLocked(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	m, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	if err := s.LockMemory(m.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "b", ""), false); !errors.Is(err, ErrMemoryLocked) {
		t.Fatalf("set: %v", err)
	}
	if err := s.ForgetMemory(m.ID, agentWrite(lead, "", "", ""), "x", false); !errors.Is(err, ErrMemoryLocked) {
		t.Fatalf("forget: %v", err)
	}
	if _, _, _, err := s.SetMemory(p.ID, MemoryWrite{Key: "ui.dates", Summary: "b", AuthorName: UserFileAuthor}, true); err != nil {
		t.Fatalf("user set: %v", err)
	}
}

func TestForgetClearsLockAndRevive(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	m, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	s.LockMemory(m.ID, true)
	user := MemoryWrite{AuthorName: UserFileAuthor}
	if err := s.ForgetMemory(m.ID, user, "old", true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetMemory(m.ID)
	if got.DeletedAt == nil {
		t.Fatalf("after forget: %+v", got)
	}
	if active, _ := s.ListMemory(p.ID, false); len(active) != 0 {
		t.Fatalf("active: %+v", active)
	}
	again, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "b", ""), false)
	if err != nil || again.ID != m.ID || again.DeletedAt != nil || again.Locked {
		t.Fatalf("revive: %+v %v", again, err)
	}
	h, _ := s.MemoryHistory(m.ID)
	var acts []string
	for _, v := range h {
		acts = append(acts, v.Action)
	}
	if strings.Join(acts, ",") != "set,forget,lock,set" || h[1].Reason != "old" {
		t.Fatalf("history: %v %+v", acts, h)
	}
}

func TestRestoreKeepsLock(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	m, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	s.LockMemory(m.ID, true)
	user := MemoryWrite{AuthorName: UserFileAuthor}
	s.ForgetMemory(m.ID, user, "", true)
	if err := s.RestoreMemory(m.ID, user); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetMemory(m.ID); got.DeletedAt != nil || !got.Locked {
		t.Fatalf("after restore: %+v", got)
	}
}

func TestMemoryLimit(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	for i := 0; i < MaxMemoryEntries; i++ {
		if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, fmt.Sprintf("k%d", i), "s", ""), false); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "extra", "s", ""), false); !errors.Is(err, ErrMemoryFull) {
		t.Fatalf("201st: %v", err)
	}
	if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "k3", "changed", ""), false); err != nil {
		t.Fatalf("update at the limit: %v", err)
	}
}

func TestCreateMemoryExists(t *testing.T) {
	s := newStore(t)
	p, _ := newProject(t, s)
	user := MemoryWrite{Key: "ui.dates", Summary: "a", AuthorName: UserFileAuthor}
	m, err := s.CreateMemory(p.ID, user, true)
	if err != nil || !m.Locked {
		t.Fatalf("create: %+v %v", m, err)
	}
	if _, err := s.CreateMemory(p.ID, user, false); !errors.Is(err, ErrMemoryExists) {
		t.Fatalf("duplicate: %v", err)
	}
	s.ForgetMemory(m.ID, user, "", true)
	again, err := s.CreateMemory(p.ID, user, false)
	if err != nil || again.ID != m.ID || again.DeletedAt != nil {
		t.Fatalf("revive: %+v %v", again, err)
	}
}

func TestListMemoryTaskRef(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	task := Task{ProjectID: p.ID, Title: "A", AssigneeID: lead.ID}
	if err := s.CreateTask(&task); err != nil {
		t.Fatal(err)
	}
	w := agentWrite(lead, "ui.dates", "a", "")
	w.TaskID = task.ID
	s.SetMemory(p.ID, w, false)
	list, err := s.ListMemory(p.ID, false)
	if err != nil || len(list) != 1 || list[0].TaskRef != task.Ref() {
		t.Fatalf("%+v %v", list, err)
	}
}

func TestSearchMemory(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "Show the date", ""), false)
	s.SetMemory(p.ID, agentWrite(lead, "api.auth", "tokens", "never store the Dâte in the DB"), false)
	gone, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "old.date", "date", ""), false)
	s.ForgetMemory(gone.ID, agentWrite(lead, "", "", ""), "", false)
	res, err := s.SearchMemory(p.ID, "Daté", 10)
	if err != nil || len(res) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if res, _ := s.SearchMemory(p.ID, "date", 1); len(res) != 1 {
		t.Fatalf("limit: %+v", res)
	}
}

func intp(n int) *int { return &n }

func near(t *testing.T, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil || got.Sub(want) > time.Minute || want.Sub(*got) > time.Minute {
		t.Fatalf("expires_at %v, want ~%v", got, want)
	}
}

// expireNow muta expires_at in trecut (simuleaza trecerea timpului).
func expireNow(t *testing.T, s *Store, id int64) {
	t.Helper()
	if _, err := s.db.Exec(`UPDATE project_memory SET expires_at = ? WHERE id = ?`, memoryTime(time.Now().Add(-time.Hour)), id); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryTTLSetAndKept(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "k", "a", "")
	w.TTLDays = intp(7)
	m, _, _, err := s.SetMemory(p.ID, w, false)
	if err != nil || m.TTLDays != 7 {
		t.Fatalf("%+v %v", m, err)
	}
	near(t, m.ExpiresAt, time.Now().AddDate(0, 0, 7))
	expireNowFuture := memoryTime(time.Now().AddDate(0, 0, 1))
	s.db.Exec(`UPDATE project_memory SET expires_at = ? WHERE id = ?`, expireNowFuture, m.ID)
	m, _, _, err = s.SetMemory(p.ID, agentWrite(lead, "k", "b", ""), false)
	if err != nil || m.TTLDays != 7 {
		t.Fatalf("kept: %+v %v", m, err)
	}
	near(t, m.ExpiresAt, time.Now().AddDate(0, 0, 7))
	w = agentWrite(lead, "k", "b", "")
	w.TTLDays = intp(0)
	m, _, _, err = s.SetMemory(p.ID, w, false)
	if err != nil || m.TTLDays != 0 || m.ExpiresAt != nil {
		t.Fatalf("permanent: %+v %v", m, err)
	}
}

func TestMemoryTTLRange(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "k", "a", "")
	w.TTLDays = intp(91)
	var in MemoryInputError
	if _, _, _, err := s.SetMemory(p.ID, w, false); !errors.As(err, &in) {
		t.Fatalf("got %v", err)
	}
}

func TestExpiredHiddenBeforeSweep(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "k", "findme", "")
	w.TTLDays = intp(7)
	m, _, _, _ := s.SetMemory(p.ID, w, false)
	expireNow(t, s, m.ID)
	if l, _ := s.ListMemory(p.ID, false); len(l) != 0 {
		t.Fatalf("list: %+v", l)
	}
	if r, _ := s.SearchMemory(p.ID, "findme", 10); len(r) != 0 {
		t.Fatalf("search: %+v", r)
	}
	g, err := s.GetMemoryByKey(p.ID, "k")
	if err != nil || !g.Expired(time.Now()) || g.DeletedAt != nil {
		t.Fatalf("get: %+v %v", g, err)
	}
}

func TestExpireMemory(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "a", "a", "")
	w.TTLDays = intp(7)
	a, _, _, _ := s.SetMemory(p.ID, w, false)
	w.Key = "b"
	b, _, _, _ := s.SetMemory(p.ID, w, false)
	s.SetMemory(p.ID, agentWrite(lead, "c", "c", ""), false)
	s.LockMemory(b.ID, true)
	expireNow(t, s, a.ID)
	expireNow(t, s, b.ID)
	got, err := s.ExpireMemory(p.ID, time.Now())
	if err != nil || len(got) != 1 || got[0].ID != a.ID {
		t.Fatalf("%+v %v", got, err)
	}
	if l, _ := s.ListMemory(p.ID, true); len(l) != 1 || l[0].ID != a.ID {
		t.Fatalf("deleted: %+v", l)
	}
	h, _ := s.MemoryHistory(a.ID)
	if h[0].Action != "forget" || h[0].AuthorName != MemoryExpiredBy || h[0].Reason != MemoryExpiredReason {
		t.Fatalf("history: %+v", h[0])
	}
	if l, _ := s.ListMemory(p.ID, false); len(l) != 2 {
		t.Fatalf("active: %+v", l)
	}
}

func TestRestoreRenewsTTL(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "a", "a", "")
	w.TTLDays = intp(7)
	a, _, _, _ := s.SetMemory(p.ID, w, false)
	expireNow(t, s, a.ID)
	s.ExpireMemory(p.ID, time.Now())
	if err := s.RestoreMemory(a.ID, MemoryWrite{AuthorName: UserFileAuthor}); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetMemory(a.ID)
	if g.DeletedAt != nil {
		t.Fatal("still deleted")
	}
	near(t, g.ExpiresAt, time.Now().AddDate(0, 0, 7))
}

func TestWriteRevivesExpired(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "a", "a", "")
	w.TTLDays = intp(7)
	a, _, _, _ := s.SetMemory(p.ID, w, false)
	expireNow(t, s, a.ID)
	m, prev, changed, err := s.SetMemory(p.ID, agentWrite(lead, "a", "a", ""), false)
	if err != nil || !changed || prev == nil || m.TTLDays != 0 || m.ExpiresAt != nil || m.DeletedAt != nil {
		t.Fatalf("%+v %v %v %v", m, prev, changed, err)
	}
	if l, _ := s.ListMemory(p.ID, false); len(l) != 1 {
		t.Fatalf("active: %+v", l)
	}
}

func TestTouchMemory(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	w := agentWrite(lead, "a", "a", "")
	w.TTLDays = intp(3)
	a, _, _, _ := s.SetMemory(p.ID, w, false)
	at := time.Now().AddDate(0, 0, 10)
	if err := s.TouchMemory(a.ID, at); err != nil {
		t.Fatal(err)
	}
	g, _ := s.GetMemory(a.ID)
	near(t, g.ExpiresAt, at.AddDate(0, 0, 3))
}

// ---- code notes ----

func codeWrite(a Agent, key, summary string, paths ...NotePath) MemoryWrite {
	w := agentWrite(a, key, summary, "")
	w.Kind, w.Paths = MemoryKindCode, paths
	return w
}

func TestExistingEntriesAreRules(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	m, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != MemoryKindRule || m.Paths != nil || m.ConfirmedAt != nil {
		t.Fatalf("%+v", m)
	}
}

func TestCodeNoteKindFixed(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	np := NotePath{Folder: 1, Path: "app/billing.go"}
	m, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "billing.flow", "flow", np), false)
	if err != nil || m.Kind != MemoryKindCode || len(m.Paths) != 1 || m.Paths[0] != np || m.ConfirmedAt == nil {
		t.Fatalf("%+v %v", m, err)
	}
	rule := agentWrite(lead, "billing.flow", "x", "")
	rule.Kind = MemoryKindRule
	_, _, _, err = s.SetMemory(p.ID, rule, false)
	var ke MemoryKindError
	if !errors.As(err, &ke) || ke.Key != "billing.flow" || ke.Existing != "code" {
		t.Fatalf("rule over code: %v", err)
	}
	if ke.Error() != "billing.flow is a code entry; use another key" {
		t.Fatalf("message: %q", ke.Error())
	}
	s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	_, _, _, err = s.SetMemory(p.ID, codeWrite(lead, "ui.dates", "x", np), false)
	if !errors.As(err, &ke) || ke.Existing != "rule" {
		t.Fatalf("code over rule: %v", err)
	}
	// a write with no kind keeps the kind and the paths of an active note
	if _, _, _, err := s.SetMemory(p.ID, MemoryWrite{Key: "billing.flow", Summary: "kept", AuthorName: "x"}, false); err != nil {
		t.Fatalf("kindless write: %v", err)
	}
	if got, _ := s.GetMemoryByKey(p.ID, "billing.flow"); got.Kind != MemoryKindCode || len(got.Paths) != 1 {
		t.Fatalf("kept: %+v", got)
	}
	// after forgetting, the key is free for the other kind
	if err := s.ForgetMemory(m.ID, agentWrite(lead, "", "", ""), "x", false); err != nil {
		t.Fatal(err)
	}
	r, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "billing.flow", "now a rule", ""), false)
	if err != nil || r.Kind != MemoryKindRule || r.Paths != nil || r.ConfirmedAt != nil {
		t.Fatalf("after forget: %+v %v", r, err)
	}
}

func TestCodeNoteRequiresPath(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	var ie MemoryInputError
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x"), false); !errors.As(err, &ie) {
		t.Fatalf("no paths: %v", err)
	}
	var many []NotePath
	for i := 0; i <= MaxNotePaths; i++ {
		many = append(many, NotePath{Folder: 1, Path: fmt.Sprintf("f%d.go", i)})
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", many...), false); !errors.As(err, &ie) {
		t.Fatalf("21 paths: %v", err)
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", many[:MaxNotePaths]...), false); err != nil {
		t.Fatalf("20 paths: %v", err)
	}
}

func TestSeparateCaps(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	np := NotePath{Folder: 1, Path: "a.go"}
	for i := 0; i < MaxMemoryEntries; i++ {
		if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, fmt.Sprintf("k%d", i), "s", ""), false); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "c.first", "s", np), false); err != nil {
		t.Fatalf("code note with 200 rules: %v", err)
	}
	// fill the code notes up to the cap by inserting rows directly
	for i := 1; i < MaxCodeNotes; i++ {
		ts := now()
		if _, err := s.db.Exec(`INSERT INTO project_memory (project_id, key, summary, author_name, kind, paths, created_at, updated_at)
			VALUES (?, ?, 's', 'x', 'code', '[{"folder":1,"path":"a.go"}]', ?, ?)`, p.ID, fmt.Sprintf("c%d", i), ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "c.extra", "s", np), false); !errors.Is(err, ErrCodeNotesFull) {
		t.Fatalf("301st code note: %v", err)
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "c1", "changed", np), false); err != nil {
		t.Fatalf("update at the cap: %v", err)
	}
	// rules are still capped by their own limit
	if _, _, _, err := s.SetMemory(p.ID, agentWrite(lead, "extra", "s", ""), false); !errors.Is(err, ErrMemoryFull) {
		t.Fatalf("201st rule: %v", err)
	}
}

func TestCodeNoteConfirmOnIdenticalWrite(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	np := NotePath{Folder: 1, Path: "a.go"}
	m1, _, _, _ := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", np), false)
	time.Sleep(2 * time.Millisecond)
	m2, _, changed, err := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", np), false)
	if err != nil || changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if m2.ConfirmedAt == nil || !m2.ConfirmedAt.After(*m1.ConfirmedAt) {
		t.Fatalf("confirmed %v -> %v", m1.ConfirmedAt, m2.ConfirmedAt)
	}
	h, _ := s.MemoryHistory(m1.ID)
	if len(h) != 2 || h[0].Action != "confirm" || h[1].Action != "set" {
		t.Fatalf("history: %+v", h)
	}
	// an identical rule write adds no version
	r, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	if _, _, changed, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false); changed {
		t.Fatal("rule changed")
	}
	if h, _ := s.MemoryHistory(r.ID); len(h) != 1 {
		t.Fatalf("rule history: %+v", h)
	}
}

func TestConfirmMemory(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	np := NotePath{Folder: 1, Path: "a.go"}
	c, _, _, _ := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", np), false)
	time.Sleep(2 * time.Millisecond)
	if err := s.ConfirmMemory(c.ID, MemoryWrite{AuthorName: UserFileAuthor}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.GetMemory(c.ID)
	if !got.ConfirmedAt.After(*c.ConfirmedAt) {
		t.Fatalf("confirmed %v -> %v", c.ConfirmedAt, got.ConfirmedAt)
	}
	h, _ := s.MemoryHistory(c.ID)
	if len(h) != 2 || h[0].Action != "confirm" || h[0].AuthorName != UserFileAuthor || len(h[0].Paths) != 1 {
		t.Fatalf("history: %+v", h)
	}
	r, _, _, _ := s.SetMemory(p.ID, agentWrite(lead, "ui.dates", "a", ""), false)
	if err := s.ConfirmMemory(r.ID, MemoryWrite{}); err == nil {
		t.Fatal("confirm on a rule")
	}
	s.ForgetMemory(c.ID, MemoryWrite{}, "", false)
	if err := s.ConfirmMemory(c.ID, MemoryWrite{}); err == nil {
		t.Fatal("confirm on a deleted note")
	}
}

func TestVersionsKeepPaths(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	a, b := NotePath{Folder: 1, Path: "a.go"}, NotePath{Folder: 2, Path: "x/b.go"}
	m, _, _, _ := s.SetMemory(p.ID, codeWrite(lead, "a.b", "x", a, b), false)
	h, _ := s.MemoryHistory(m.ID)
	if len(h) != 1 || len(h[0].Paths) != 2 || h[0].Paths[1] != b {
		t.Fatalf("%+v", h)
	}
	if _, _, _, err := s.SetMemory(p.ID, codeWrite(lead, "a.b", "y", a), false); err != nil {
		t.Fatal(err)
	}
	h, _ = s.MemoryHistory(m.ID)
	if len(h[0].Paths) != 1 || len(h[1].Paths) != 2 {
		t.Fatalf("%+v", h)
	}
}

// ---- ranked search ----

func TestSearchAnyWord(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	s.SetMemory(p.ID, agentWrite(lead, "api.auth", "tokens live in Redis", ""), false)
	res, err := s.SearchMemory(p.ID, "redis zzzunknown", 10)
	if err != nil || len(res) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if res, _ := s.SearchMemory(p.ID, "zzzunknown", 10); len(res) != 0 {
		t.Fatalf("score 0 must drop: %+v", res)
	}
}

func TestSearchRanksKeyPartHigher(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	// older entry has the word only in the body; the newer one would win on recency alone
	s.SetMemory(p.ID, agentWrite(lead, "a.one", "x", "mentions billing here"), false)
	s.SetMemory(p.ID, agentWrite(lead, "billing.flow", "y", ""), false)
	s.SetMemory(p.ID, agentWrite(lead, "c.two", "z", "mentions billing too"), false)
	res, _ := s.SearchMemory(p.ID, "billing", 10)
	if len(res) != 3 || res[0].Key != "billing.flow" {
		t.Fatalf("%+v", res)
	}
}

func TestSearchByPath(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	s.SetMemory(p.ID, codeWrite(lead, "billing.notes", "careful", NotePath{Folder: 1, Path: "app/Billing"}), false)
	s.SetMemory(p.ID, codeWrite(lead, "whole.folder", "everything", NotePath{Folder: 1, Path: ""}), false)
	res, err := s.SearchMemory(p.ID, "app/Billing/Invoice.php", 10)
	if err != nil || len(res) != 1 || res[0].Key != "billing.notes" {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSearchBothKinds(t *testing.T) {
	s := newStore(t)
	p, lead := newProject(t, s)
	s.SetMemory(p.ID, agentWrite(lead, "rule.cache", "cache invalidation rule", ""), false)
	s.SetMemory(p.ID, codeWrite(lead, "code.cache", "cache layer quirk", NotePath{Folder: 1, Path: "cache.go"}), false)
	res, _ := s.SearchMemory(p.ID, "cache", 10)
	if len(res) != 2 {
		t.Fatalf("%+v", res)
	}
}

func TestMemoryScore(t *testing.T) {
	m := Memory{Key: "api.auth_token", Summary: "Tokens", Body: "stored hashed",
		Paths: []NotePath{{Folder: 1, Path: "src/Billing/Invoice.php"}}}
	cases := []struct {
		words []string
		want  int
	}{
		{[]string{"auth"}, 2},
		{[]string{"token"}, 2},
		{[]string{"tokens"}, 1},
		{[]string{"hashed"}, 1},
		{[]string{"invoice"}, 2},
		{[]string{"billing"}, 2},
		{[]string{"nothing"}, 0},
		{[]string{"auth", "hashed", "nothing"}, 3},
	}
	for _, c := range cases {
		if got := memoryScore(m, c.words, nil); got != c.want {
			t.Errorf("%v: got %d want %d", c.words, got, c.want)
		}
	}
}
