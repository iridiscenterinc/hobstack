package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// notesFolders makes two real folders "web" and "api" with a file src/a.go each.
func notesFolders(t *testing.T) []Folder {
	t.Helper()
	web, api := t.TempDir(), t.TempDir()
	for _, d := range []string{web, api} {
		if err := os.MkdirAll(filepath.Join(d, "src"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "src", "a.go"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return []Folder{{ID: 1, Name: "web", Path: web}, {ID: 2, Name: "api", Path: api}}
}

func TestResolveNotePath(t *testing.T) {
	fs := notesFolders(t)
	web, api := fs[0], fs[1]
	cases := []struct {
		raw  string
		want NotePath
	}{
		{"src/a.go", NotePath{web.ID, "src/a.go"}},
		{`src\a.go`, NotePath{web.ID, "src/a.go"}},
		{"api/src/a.go", NotePath{api.ID, "src/a.go"}},
		{filepath.Join(api.Path, "src", "a.go"), NotePath{api.ID, "src/a.go"}},
		{".", NotePath{web.ID, ""}},
		{api.Path, NotePath{api.ID, ""}},
		{"api", NotePath{api.ID, ""}},
	}
	for _, c := range cases {
		got, err := ResolveNotePath(fs, web, c.raw)
		if err != nil || got != c.want {
			t.Errorf("%q: got %+v, %v; want %+v", c.raw, got, err, c.want)
		}
	}
	for _, raw := range []string{"../x", "src/../../x", "/etc/passwd", "", "  "} {
		if _, err := ResolveNotePath(fs, web, raw); err == nil {
			t.Errorf("%q: want error", raw)
		} else if _, ok := err.(MemoryInputError); !ok {
			t.Errorf("%q: error type %T", raw, err)
		}
	}
}

func TestResolveNotePathsMissing(t *testing.T) {
	s := newStore(t)
	d1, d2 := t.TempDir(), t.TempDir()
	p := Project{Name: "P", Goal: "g", Workdir: d1, Folders: []Folder{{Name: "web", Path: d1}, {Name: "api", Path: d2}}}
	if _, err := s.CreateProject(&p); err != nil {
		t.Fatal(err)
	}
	fs, _ := s.ListFolders(p.ID)
	if err := os.WriteFile(filepath.Join(d1, "ok.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := s.ResolveNotePaths(p.ID, fs[0], []string{"ok.go", "./ok.go"}, nil)
	if err != nil || len(got) != 1 {
		t.Fatalf("dedupe: %+v %v", got, err)
	}
	_, err = s.ResolveNotePaths(p.ID, fs[0], []string{"nope.go", "api/gone.go"}, nil)
	if err == nil || !strings.Contains(err.Error(), "nope.go") || !strings.Contains(err.Error(), "api/gone.go") {
		t.Fatalf("missing: %v", err)
	}
	keep := []NotePath{{fs[0].ID, "nope.go"}}
	if got, err = s.ResolveNotePaths(p.ID, fs[0], []string{"nope.go"}, keep); err != nil || len(got) != 1 {
		t.Fatalf("keep: %+v %v", got, err)
	}
	many := make([]string, MaxNotePaths+1)
	for i := range many {
		many[i] = "f" + string(rune('a'+i)) + ".go"
	}
	if _, err = s.ResolveNotePaths(p.ID, fs[0], many, many2keep(fs[0].ID, many)); err == nil {
		t.Fatal("want too many paths error")
	}
}

func many2keep(folder int64, raw []string) []NotePath {
	var k []NotePath
	for _, r := range raw {
		k = append(k, NotePath{folder, r})
	}
	return k
}

func TestNoteCovers(t *testing.T) {
	file := NotePath{1, "src/a/b.go"}
	for _, c := range []struct {
		note NotePath
		want bool
	}{
		{NotePath{1, ""}, true},
		{NotePath{1, "src"}, true},
		{NotePath{1, "src/a"}, true},
		{NotePath{1, "src/a/b.go"}, true},
		{NotePath{1, "src/a/b"}, false},
		{NotePath{2, ""}, false},
	} {
		if got := NoteCovers(c.note, file); got != c.want {
			t.Errorf("%+v: %v", c.note, got)
		}
	}
	if NoteCovers(NotePath{1, "src/a"}, NotePath{1, "src/ab.go"}) {
		t.Error("src/a must not cover src/ab.go")
	}
}

func TestNotePathLabelAndAbs(t *testing.T) {
	fs := notesFolders(t)
	if got := NotePathLabel(fs[:1], NotePath{1, "src/a.go"}); got != "src/a.go" {
		t.Error(got)
	}
	if got := NotePathLabel(fs, NotePath{1, "src/a.go"}); got != "web/src/a.go" {
		t.Error(got)
	}
	if got := NotePathLabel(fs, NotePath{2, ""}); got != "api" {
		t.Error(got)
	}
	abs, ok := NotePathAbs(fs, NotePath{2, "src/a.go"})
	if !ok || abs != filepath.Join(fs[1].Path, "src", "a.go") {
		t.Error(abs, ok)
	}
	if _, ok := NotePathAbs(fs, NotePath{9, "x"}); ok {
		t.Error("unknown folder")
	}
	if missing := MissingNotePaths(fs, []NotePath{{1, "src/a.go"}, {1, "no"}, {9, "x"}}); len(missing) != 2 {
		t.Error(missing)
	}
}

func TestResolveNotePathNameCollision(t *testing.T) {
	mk := func(dir string, files ...string) {
		for _, f := range files {
			full := filepath.Join(dir, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// (a) one folder named "app" with an app/ subdirectory: never strip the prefix.
	d := t.TempDir()
	mk(d, "app/Models/User.php")
	one := []Folder{{ID: 1, Name: "app", Path: d}}
	for raw, want := range map[string]NotePath{
		"app/Models/User.php": {1, "app/Models/User.php"},
		"app":                 {1, "app"},
	} {
		if got, err := ResolveNotePath(one, one[0], raw); err != nil || got != want {
			t.Errorf("single %q: %+v %v", raw, got, err)
		}
	}
	// (b) two folders: the app folder has no x.php, home web/app/x.php exists -> home.
	web, app := t.TempDir(), t.TempDir()
	mk(web, "app/x.php")
	two := []Folder{{ID: 1, Name: "web", Path: web}, {ID: 2, Name: "app", Path: app}}
	if got, err := ResolveNotePath(two, two[0], "app/x.php"); err != nil || got != (NotePath{1, "app/x.php"}) {
		t.Errorf("b: %+v %v", got, err)
	}
	// (c) the app folder has x.php -> prefix reading.
	mk(app, "x.php")
	if got, err := ResolveNotePath(two, two[0], "app/x.php"); err != nil || got != (NotePath{2, "x.php"}) {
		t.Errorf("c: %+v %v", got, err)
	}
}

// ---- staleness ----

type stalenessEnv struct {
	s       *Store
	p       Project
	lead    Agent
	folders []Folder
	dirWeb  string
	dirAPI  string
}

func newStalenessEnv(t *testing.T) stalenessEnv {
	t.Helper()
	s := newStore(t)
	web, api := t.TempDir(), t.TempDir()
	for _, d := range []string{web, api} {
		os.MkdirAll(filepath.Join(d, "src"), 0o755)
		os.WriteFile(filepath.Join(d, "src", "a.go"), []byte("x"), 0o644)
	}
	p := Project{Name: "P", Goal: "g", Workdir: web, Folders: []Folder{{Name: "web", Path: web}, {Name: "api", Path: api}}}
	lead, err := s.CreateProject(&p)
	if err != nil {
		t.Fatal(err)
	}
	fs, _ := s.ListFolders(p.ID)
	return stalenessEnv{s, p, lead, fs, web, api}
}

// note writes a code note on web/src/a.go (or the given paths) and returns it.
func (e stalenessEnv) note(t *testing.T, taskID int64, paths ...NotePath) Memory {
	t.Helper()
	if len(paths) == 0 {
		paths = []NotePath{{e.folders[0].ID, "src/a.go"}}
	}
	w := codeWrite(e.lead, "web.a", "about a", paths...)
	w.TaskID = taskID
	m, _, _, err := e.s.SetMemory(e.p.ID, w, false)
	if err != nil {
		t.Fatal(err)
	}
	m, _ = e.s.GetMemory(m.ID)
	return m
}

// task creates a task in the status with one change, accepted at the given times.
func (e stalenessEnv) task(t *testing.T, status string, agent *Agent, kind, path string, accepted ...time.Time) Task {
	t.Helper()
	tk := Task{ProjectID: e.p.ID, Title: "t", AssigneeID: e.lead.ID}
	if err := e.s.CreateTask(&tk); err != nil {
		t.Fatal(err)
	}
	tk.Status = status
	if err := e.s.SaveTask(&tk); err != nil {
		t.Fatal(err)
	}
	for _, at := range accepted {
		e.s.AddTaskEvent(&TaskEvent{TaskID: tk.ID, At: at, Kind: "accepted", Actor: "Lead"})
	}
	c := TaskChange{TaskID: tk.ID, RunID: "r", Kind: kind, Tool: "Edit", Path: path}
	if agent != nil {
		c.AgentID = &agent.ID
	}
	if err := e.s.AddTaskChanges([]TaskChange{c}); err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestStalenessDoneOnly(t *testing.T) {
	e := newStalenessEnv(t)
	n := e.note(t, 0)
	after := n.ConfirmedAt.Add(time.Hour)
	done := e.task(t, StatusDone, nil, "edit", "src/a.go", after)
	e.task(t, StatusInProgress, nil, "edit", "src/a.go", after)
	e.task(t, StatusArchived, nil, "edit", "src/a.go", after)
	got, err := e.s.CodeNoteStaleness(e.p.ID)
	if err != nil {
		t.Fatal(err)
	}
	st := got[n.ID]
	if len(st.Tasks) != 1 || st.Tasks[0] != done.Ref() || !st.Stale() {
		t.Fatalf("got %+v", got)
	}
}

func TestStalenessOwnTaskExcluded(t *testing.T) {
	e := newStalenessEnv(t)
	own := e.task(t, StatusDone, nil, "edit", "src/a.go")
	n := e.note(t, own.ID)
	e.s.AddTaskEvent(&TaskEvent{TaskID: own.ID, At: n.ConfirmedAt.Add(time.Hour), Kind: "accepted", Actor: "Lead"})
	got, _ := e.s.CodeNoteStaleness(e.p.ID)
	if len(got) != 0 {
		t.Fatalf("own task counted: %+v", got)
	}
}

func TestStalenessAcceptTime(t *testing.T) {
	e := newStalenessEnv(t)
	n := e.note(t, 0)
	late := e.task(t, StatusDone, nil, "edit", "src/a.go", n.ConfirmedAt.Add(time.Hour))
	e.task(t, StatusDone, nil, "edit", "src/a.go", n.ConfirmedAt.Add(-time.Hour))
	got, _ := e.s.CodeNoteStaleness(e.p.ID)
	if st := got[n.ID]; len(st.Tasks) != 1 || st.Tasks[0] != late.Ref() {
		t.Fatalf("got %+v", got)
	}
}

func TestStalenessDeleteAndMissing(t *testing.T) {
	e := newStalenessEnv(t)
	n := e.note(t, 0)
	tk := e.task(t, StatusDone, nil, "delete", "src/a.go", n.ConfirmedAt.Add(time.Hour))
	got, _ := e.s.CodeNoteStaleness(e.p.ID)
	if st := got[n.ID]; len(st.Tasks) != 1 || st.Tasks[0] != tk.Ref() {
		t.Fatalf("delete: %+v", got)
	}
	// A path removed from disk is reported with no task.
	e2 := newStalenessEnv(t)
	n2 := e2.note(t, 0)
	os.Remove(filepath.Join(e2.dirWeb, "src", "a.go"))
	got, _ = e2.s.CodeNoteStaleness(e2.p.ID)
	st := got[n2.ID]
	if len(st.Tasks) != 0 || len(st.Missing) != 1 || !st.Stale() {
		t.Fatalf("missing: %+v", got)
	}
}

func TestStalenessAgentFolder(t *testing.T) {
	e := newStalenessEnv(t)
	webAgent := newAgent(t, e.s, e.p.ID, "W", nil)
	webAgent.FolderID = &e.folders[0].ID
	apiAgent := newAgent(t, e.s, e.p.ID, "A", nil)
	apiAgent.FolderID = &e.folders[1].ID
	if _, err := e.s.db.Exec(`UPDATE agents SET folder_id = ? WHERE id = ?`, e.folders[1].ID, apiAgent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.db.Exec(`UPDATE agents SET folder_id = ? WHERE id = ?`, e.folders[0].ID, webAgent.ID); err != nil {
		t.Fatal(err)
	}
	nWeb := e.note(t, 0, NotePath{e.folders[0].ID, "src/a.go"})
	w := codeWrite(e.lead, "api.a", "about api a", NotePath{e.folders[1].ID, "src/a.go"})
	nAPI, _, _, err := e.s.SetMemory(e.p.ID, w, false)
	if err != nil {
		t.Fatal(err)
	}
	nAPI, _ = e.s.GetMemory(nAPI.ID)
	e.task(t, StatusDone, &webAgent, "edit", "src/a.go", nWeb.ConfirmedAt.Add(time.Hour))
	got, _ := e.s.CodeNoteStaleness(e.p.ID)
	if len(got[nWeb.ID].Tasks) != 1 || len(got[nAPI.ID].Tasks) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestTaskTouchedPaths(t *testing.T) {
	e := newStalenessEnv(t)
	root := e.task(t, StatusDone, nil, "edit", "src/a.go")
	child := Task{ProjectID: e.p.ID, Title: "c", AssigneeID: e.lead.ID, ParentTaskID: &root.ID, ThreadID: &root.ID}
	sib := Task{ProjectID: e.p.ID, Title: "s", AssigneeID: e.lead.ID, ThreadID: &root.ID}
	other := Task{ProjectID: e.p.ID, Title: "o", AssigneeID: e.lead.ID}
	for _, tk := range []*Task{&child, &sib, &other} {
		if err := e.s.CreateTask(tk); err != nil {
			t.Fatal(err)
		}
	}
	e.s.AddTaskChanges([]TaskChange{
		{TaskID: child.ID, RunID: "r", Kind: "create", Tool: "Write", Path: "src/b.go"},
		{TaskID: child.ID, RunID: "r", Kind: "edit", Tool: "Edit", Path: "src/a.go"},
		{TaskID: child.ID, RunID: "r", Kind: "command", Tool: "Bash", Command: "ls"},
		{TaskID: sib.ID, RunID: "r", Kind: "delete", Tool: "Shell", Path: "src/c.go"},
		{TaskID: other.ID, RunID: "r", Kind: "edit", Tool: "Edit", Path: "src/z.go"},
	})
	got, err := e.s.TaskTouchedPaths(child.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := e.folders[0].ID
	want := map[NotePath]bool{{h, "src/a.go"}: true, {h, "src/b.go"}: true, {h, "src/c.go"}: true}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, p := range got {
		if !want[p] {
			t.Fatalf("unexpected %+v in %+v", p, got)
		}
	}
}

func TestConfirmInOwnTaskNotStale(t *testing.T) {
	e := newStalenessEnv(t)
	n := e.note(t, 0)
	own := e.task(t, StatusInProgress, nil, "edit", "src/a.go")
	w := codeWrite(e.lead, "web.a", "about a", NotePath{e.folders[0].ID, "src/a.go"})
	w.TaskID = own.ID
	if _, _, changed, err := e.s.SetMemory(e.p.ID, w, false); err != nil || changed {
		t.Fatalf("confirm: %v changed=%v", err, changed)
	}
	own.Status = StatusDone
	e.s.SaveTask(&own)
	c, _ := e.s.GetMemory(n.ID)
	e.s.AddTaskEvent(&TaskEvent{TaskID: own.ID, At: c.ConfirmedAt.Add(time.Hour), Kind: "accepted", Actor: "Lead"})
	got, _ := e.s.CodeNoteStaleness(e.p.ID)
	if len(got) != 0 {
		t.Fatalf("flagged by its own task: %+v", got)
	}
}

func TestCodeNoteWholeFolderPath(t *testing.T) {
	e := newStalenessEnv(t)
	n := e.note(t, 0, NotePath{e.folders[0].ID, ""})
	if len(n.Paths) != 1 || n.Paths[0].Path != "" {
		t.Fatalf("got %+v", n.Paths)
	}
	w := codeWrite(e.lead, "x.y", "s", NotePath{0, ""})
	if _, _, _, err := e.s.SetMemory(e.p.ID, w, false); err == nil {
		t.Fatal("empty path without folder accepted")
	}
}

func TestCodeNoteIsPermanent(t *testing.T) {
	e := newStalenessEnv(t)
	ttl := 30
	w := codeWrite(e.lead, "web.a", "about a", NotePath{e.folders[0].ID, "src/a.go"})
	w.TTLDays = &ttl
	m, _, _, err := e.s.SetMemory(e.p.ID, w, false)
	if err != nil {
		t.Fatal(err)
	}
	m, _ = e.s.GetMemory(m.ID)
	if m.TTLDays != 0 || m.ExpiresAt != nil {
		t.Fatalf("ttl %d expires %v", m.TTLDays, m.ExpiresAt)
	}
}
