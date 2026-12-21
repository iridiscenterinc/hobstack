package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"hobstack/internal/store"
)

func TestOverlaps(t *testing.T) {
	ps := []store.Project{
		{ID: 1, Name: "Shop", Folders: []store.Folder{{Path: "/w/shop"}, {Path: "/w/shop/landing"}}},
		{ID: 2, Name: "Api", Folders: []store.Folder{{Path: "/w/api/"}}},
		{ID: 3, Name: "Other", Folders: []store.Folder{{Path: "/w/shopping"}}},
	}
	got := overlaps(ps, 0, "/w/shop/landing")
	if len(got) != 1 || got[0].ID != 1 || got[0].Relation != "same" {
		t.Fatalf("same wins over inside: %+v", got)
	}
	if got := overlaps(ps, 0, "/w/api/src"); len(got) != 1 || got[0].Relation != "inside" || got[0].Path != "/w/api" {
		t.Fatalf("inside: %+v", got)
	}
	if got := overlaps(ps, 0, "/w"); len(got) != 3 || got[0].Relation != "contains" {
		t.Fatalf("contains: %+v", got)
	}
	if got := overlaps(ps, 1, "/w/shop"); len(got) != 0 {
		t.Fatalf("the project itself and a name prefix (shopping) are not overlaps: %+v", got)
	}
}

func TestFolderOverlapRoute(t *testing.T) {
	e := setup(t)
	dir := t.TempDir()
	p := e.createProject(t, dir)
	get := func(path string, except int64) []folderOverlapHit {
		q := url.Values{"path": {path}}
		if except != 0 {
			q.Set("project", itoa(except))
		}
		code, raw := e.do(t, "GET", "/api/folder-overlap?"+q.Encode(), nil)
		if code != http.StatusOK {
			t.Fatalf("%d %s", code, raw)
		}
		var res struct{ Projects []folderOverlapHit }
		json.Unmarshal(raw, &res)
		return res.Projects
	}
	if hits := get(filepath.Join(dir, "src"), 0); len(hits) != 1 || hits[0].ID != p.ID || hits[0].Relation != "inside" {
		t.Fatalf("hits: %+v", hits)
	}
	if hits := get(dir, p.ID); len(hits) != 0 {
		t.Fatalf("its own folder: %+v", hits)
	}
	if hits := get("relative/path", 0); len(hits) != 0 {
		t.Fatalf("relative: %+v", hits)
	}
}
