package web

import (
	"encoding/json"
	"hobstack/internal/codenotes"
	"hobstack/internal/runner"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMemoryAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/memory"
	code, raw := e.do(t, "POST", base, map[string]any{"key": "UI Dates", "summary": "DD.MM.YYYY", "body": "everywhere", "locked": true})
	if code != 201 {
		t.Fatalf("create: %d %s", code, raw)
	}
	var m struct {
		ID         int64  `json:"id"`
		Key        string `json:"key"`
		Locked     bool   `json:"locked"`
		AuthorName string `json:"authorName"`
	}
	json.Unmarshal(raw, &m)
	if m.Key != "ui-dates" || !m.Locked || m.AuthorName != "You" {
		t.Fatalf("%s", raw)
	}
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "ui-dates", "summary": "x"}); code != 409 {
		t.Fatalf("duplicate: %d", code)
	}
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "a/b", "summary": "x"}); code != 400 {
		t.Fatalf("bad key: %d", code)
	}
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "a.b", "summary": " "}); code != 400 {
		t.Fatalf("empty summary: %d", code)
	}
	one := "/api/memory/" + itoa(m.ID)
	if code, raw := e.do(t, "PUT", one, map[string]any{"summary": "DD.MM.YYYY always", "body": ""}); code != 200 || !strings.Contains(string(raw), "always") {
		t.Fatalf("edit locked: %d %s", code, raw)
	}
	if code, _ := e.do(t, "PUT", one+"/lock", map[string]any{"locked": false}); code != 204 {
		t.Fatalf("unlock: %d", code)
	}
	if code, _ := e.do(t, "DELETE", one, nil); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	_, raw = e.do(t, "GET", base, nil)
	if strings.Contains(string(raw), "ui-dates") {
		t.Fatalf("deleted still listed: %s", raw)
	}
	_, raw = e.do(t, "GET", base+"?deleted=1", nil)
	if !strings.Contains(string(raw), "ui-dates") {
		t.Fatalf("deleted list: %s", raw)
	}
	if code, _ := e.do(t, "POST", one+"/restore", nil); code != 204 {
		t.Fatalf("restore: %d", code)
	}
	_, raw = e.do(t, "GET", one+"/history", nil)
	var h []struct{ Action string }
	json.Unmarshal(raw, &h)
	var acts []string
	for _, v := range h {
		acts = append(acts, v.Action)
	}
	if strings.Join(acts, ",") != "restore,forget,unlock,set,lock,set" {
		t.Fatalf("history: %v", acts)
	}
	if code, _ := e.do(t, "GET", "/api/memory/999/history", nil); code != 404 {
		t.Fatalf("missing: %d", code)
	}
}

func TestMemoryListInIndex(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/memory"
	for i := 0; i < 42; i++ {
		if code, raw := e.do(t, "POST", base, map[string]any{"key": "k" + itoa(int64(i)), "summary": "short"}); code != 201 {
			t.Fatalf("create %d: %d %s", i, code, raw)
		}
	}
	_, raw := e.do(t, "GET", base, nil)
	var list []struct {
		Key     string `json:"key"`
		InIndex bool   `json:"inIndex"`
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 42 {
		t.Fatalf("%v %d", err, len(list))
	}
	in := 0
	for i, m := range list {
		if m.InIndex {
			in++
			if i >= 40 {
				t.Fatalf("row %d in index", i)
			}
		}
	}
	if in != 40 {
		t.Fatalf("in index: %d", in)
	}
}

func TestMemoryTTLAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/memory"
	code, raw := e.do(t, "POST", base, map[string]any{"key": "deploy.window", "summary": "Fridays", "ttlDays": 30})
	var m struct {
		ID        int64   `json:"id"`
		TTLDays   int     `json:"ttlDays"`
		ExpiresAt *string `json:"expiresAt"`
	}
	json.Unmarshal(raw, &m)
	if code != 201 || m.TTLDays != 30 || m.ExpiresAt == nil {
		t.Fatalf("create: %d %s", code, raw)
	}
	one := "/api/memory/" + itoa(m.ID)
	code, raw = e.do(t, "PUT", one, map[string]any{"summary": "Fridays", "body": "", "ttlDays": 7})
	m.ExpiresAt = nil
	json.Unmarshal(raw, &m)
	if code != 200 || m.TTLDays != 7 || m.ExpiresAt == nil {
		t.Fatalf("ttl 7: %d %s", code, raw)
	}
	// 	// without ttlDays: it stays
	code, raw = e.do(t, "PUT", one, map[string]any{"summary": "Fridays only", "body": ""})
	json.Unmarshal(raw, &m)
	if code != 200 || m.TTLDays != 7 {
		t.Fatalf("no field: %d %s", code, raw)
	}
	if code, _ := e.do(t, "PUT", one, map[string]any{"summary": "x", "body": "", "ttlDays": 91}); code != 400 {
		t.Fatalf("ttl 91: %d", code)
	}
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "a.b", "summary": "x", "ttlDays": 91}); code != 400 {
		t.Fatalf("create ttl 91: %d", code)
	}
	code, raw = e.do(t, "PUT", one, map[string]any{"summary": "Fridays only", "body": "", "ttlDays": 0})
	m.ExpiresAt = nil
	json.Unmarshal(raw, &m)
	if code != 200 || m.TTLDays != 0 || m.ExpiresAt != nil {
		t.Fatalf("permanent: %d %s", code, raw)
	}
}

func TestCodeNotesAPI(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "app"), 0o755)
	os.WriteFile(filepath.Join(dir, "app", "a.go"), []byte("x"), 0o644)
	p := e.createProject(t, dir)
	folders, _ := e.st.ListFolders(p.ID)
	fid := folders[0].ID
	base := "/api/projects/" + itoa(p.ID) + "/memory"
	code, raw := e.do(t, "POST", base, map[string]any{"key": "app.core", "summary": "core", "kind": "code",
		"paths": []map[string]any{{"folder": fid, "path": "app/a.go"}}})
	if code != 201 {
		t.Fatalf("create: %d %s", code, raw)
	}
	var m struct {
		ID    int64 `json:"id"`
		Kind  string
		Paths []struct {
			Folder int64
			Path   string
		}
	}
	json.Unmarshal(raw, &m)
	if m.Kind != "code" || len(m.Paths) != 1 || m.Paths[0].Path != "app/a.go" {
		t.Fatalf("%s", raw)
	}
	// a missing file, an unknown folder
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "app.x", "summary": "x", "kind": "code",
		"paths": []map[string]any{{"folder": fid, "path": "nope.go"}}}); code != 400 {
		t.Fatalf("missing file: %d", code)
	}
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "app.y", "summary": "x", "kind": "code",
		"paths": []map[string]any{{"folder": 9999, "path": "a.go"}}}); code != 400 {
		t.Fatalf("unknown folder: %d", code)
	}
	// list: pathLabels, stale null, not in the index
	_, raw = e.do(t, "GET", base, nil)
	var list []struct {
		Key        string
		PathLabels []string        `json:"pathLabels"`
		Stale      json.RawMessage `json:"stale"`
		InIndex    bool            `json:"inIndex"`
	}
	json.Unmarshal(raw, &list)
	if len(list) != 1 || list[0].PathLabels[0] != "app/a.go" || string(list[0].Stale) != "null" || list[0].InIndex {
		t.Fatalf("list: %s", raw)
	}
	// a file that disappears makes the note stale with a label
	os.Remove(filepath.Join(dir, "app", "a.go"))
	_, raw = e.do(t, "GET", base, nil)
	if !strings.Contains(string(raw), `"missingLabels":["app/a.go"]`) {
		t.Fatalf("stale: %s", raw)
	}
	os.WriteFile(filepath.Join(dir, "app", "a.go"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("x"), 0o644)
	one := "/api/memory/" + itoa(m.ID)
	// PUT without paths keeps them; with paths replaces
	if code, raw := e.do(t, "PUT", one, map[string]any{"summary": "core 2", "body": ""}); code != 200 || !strings.Contains(string(raw), "app/a.go") {
		t.Fatalf("keep: %d %s", code, raw)
	}
	if code, raw := e.do(t, "PUT", one, map[string]any{"summary": "core 2", "body": "", "paths": []map[string]any{{"folder": fid, "path": "b.go"}}}); code != 200 || !strings.Contains(string(raw), "b.go") || strings.Contains(string(raw), "app/a.go") {
		t.Fatalf("replace: %d %s", code, raw)
	}
	if code, raw := e.do(t, "POST", one+"/confirm", nil); code != 200 || !strings.Contains(string(raw), `"key":"app.core"`) {
		t.Fatalf("confirm: %d %s", code, raw)
	}
	// an existing key stays a conflict whatever the kind; confirm on a rule is a 400
	if code, _ := e.do(t, "POST", base, map[string]any{"key": "app.core", "summary": "x", "kind": "rule"}); code != 409 {
		t.Fatalf("kind conflict: %d", code)
	}
	_, raw = e.do(t, "POST", base, map[string]any{"key": "a.rule", "summary": "x"})
	var r struct{ ID int64 }
	json.Unmarshal(raw, &r)
	if code, _ := e.do(t, "POST", "/api/memory/"+itoa(r.ID)+"/confirm", nil); code != 400 {
		t.Fatalf("confirm rule: %d", code)
	}
}

func TestMemoryMapAPI(t *testing.T) {
	e := setup(t)
	p := e.createProject(t, t.TempDir())
	base := "/api/projects/" + itoa(p.ID) + "/memory/map"
	if code, _ := e.do(t, "POST", base, nil); code != 503 {
		t.Fatalf("no manager: %d", code)
	}
	e.srv.SetCodeNotes(codenotes.New(&stopStarter{}, e.st, func(int64) {}, "http://127.0.0.1:0", t.TempDir()))
	if code, raw := e.do(t, "POST", base, nil); code != 202 {
		t.Fatalf("start: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", base, nil); code != 409 {
		t.Fatalf("busy: %d", code)
	}
	code, raw := e.do(t, "GET", base, nil)
	if code != 200 || !strings.Contains(string(raw), `"running":true`) || !strings.Contains(string(raw), `"last"`) {
		t.Fatalf("status: %d %s", code, raw)
	}
	if code, _ := e.do(t, "POST", base+"/stop", nil); code != 204 {
		t.Fatalf("stop: %d", code)
	}
	_, raw = e.do(t, "GET", base, nil)
	if !strings.Contains(string(raw), `"running":false`) {
		t.Fatalf("after stop: %s", raw)
	}
}

// stopStarter: a run that ends when it is stopped.
type stopStarter struct{ done func(runner.Outcome) }

func (f *stopStarter) Start(_ runner.Spec, d func(runner.Outcome)) (*runner.Run, error) {
	f.done = d
	return nil, nil
}
func (f *stopStarter) Stop(string) error { f.done(runner.Outcome{}); return nil }

// the run's turn lists the code areas and which ones the code notes cover; GET .../memory/map does not show them
func TestMemoryMapAreasOnlyInTurn(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	writeCode(t, dir, "app/Domains/Awb/A.php", "app/Domains/Awb/B.php", "app/Domains/Awb/C.php",
		"app/Domains/Lockers/A.php", "app/Domains/Lockers/B.php", "app/Domains/Lockers/C.php")
	p := e.createProject(t, dir)
	if code, raw := e.do(t, "POST", "/api/projects/"+itoa(p.ID)+"/memory", map[string]any{"key": "awb.flow", "summary": "x",
		"kind": "code", "paths": []map[string]any{{"folder": p.Folders[0].ID, "path": "app/Domains/Awb/A.php"}}}); code != 201 {
		t.Fatalf("note: %d %s", code, raw)
	}
	base := "/api/projects/" + itoa(p.ID) + "/memory/map"
	if _, raw := e.do(t, "GET", base, nil); strings.Contains(string(raw), "areas") {
		t.Fatalf("GET map shows areas: %s", raw)
	}
	fs := &specStarter{}
	e.srv.SetCodeNotes(codenotes.New(fs, e.st, func(int64) {}, "http://127.0.0.1:0", t.TempDir()))
	if code, raw := e.do(t, "POST", base, nil); code != 202 {
		t.Fatalf("start: %d %s", code, raw)
	}
	if !strings.Contains(fs.spec.Prompt, "app/Domains/Lockers (3 code files): not covered") {
		t.Fatalf("turn without areas:\n%s", fs.spec.Prompt)
	}
}

// a new project whose folder holds code starts the init run by itself; an empty folder does not
func TestNewProjectMapsCode(t *testing.T) {
	e := setup(t)
	ch := &chanStarter{started: make(chan runner.Spec, 2)}
	e.srv.SetCodeNotes(codenotes.New(ch, e.st, func(int64) {}, "http://127.0.0.1:0", t.TempDir()))

	e.createProject(t, t.TempDir()) // empty: nothing to map
	select {
	case <-ch.started:
		t.Fatal("init run started on an empty folder")
	case <-time.After(300 * time.Millisecond):
	}

	dir := t.TempDir()
	writeCode(t, dir, "app/Domains/Awb/A.php", "app/Domains/Awb/B.php", "app/Domains/Awb/C.php")
	e.createProject(t, dir)
	select {
	case spec := <-ch.started:
		if !strings.Contains(spec.Prompt, "app/Domains/Awb (3 code files)") {
			t.Fatalf("turn:\n%s", spec.Prompt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("init run did not start for a project with code")
	}
}

func writeCode(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, f), []byte("<?php"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type chanStarter struct{ started chan runner.Spec }

func (f *chanStarter) Start(s runner.Spec, _ func(runner.Outcome)) (*runner.Run, error) {
	f.started <- s
	return nil, nil
}
func (f *chanStarter) Stop(string) error { return nil }

type specStarter struct{ spec runner.Spec }

func (f *specStarter) Start(s runner.Spec, _ func(runner.Outcome)) (*runner.Run, error) {
	f.spec = s
	return nil, nil
}
func (f *specStarter) Stop(string) error { return nil }
