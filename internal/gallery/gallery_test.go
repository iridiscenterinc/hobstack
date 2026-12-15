package gallery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// An index with an old "packages" list (ignored), a good mod and two invalid ones.
const galleryJSON = `{"schema":1,"generated":"2026-12-01T00:00:00Z",
 "packages":[{"repo":"o/p","path":"","name":"Old package"}],
 "mods":[
 {"kind":"mod","repo":"o/r","path":"","name":"Good","slug":"good","version":"1.0.0","commit":"abc1234","stars":3},
 {"repo":"not a repo","name":"Bad"},
 {"repo":"o/r2","path":"../x","name":"BadPath"}]}`

func TestGalleryIndexCachedAndOffline(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "boom", 500)
			return
		}
		w.Write([]byte(galleryJSON))
	}))
	defer srv.Close()

	dir := t.TempDir()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	g := &Gallery{URL: srv.URL, HTTP: srv.Client(), DiskPath: filepath.Join(dir, "gallery.json"),
		Now: func() time.Time { return now }}

	idx, st, err := g.Index(context.Background())
	if err != nil || st.Offline {
		t.Fatalf("first: %v %+v", err, st)
	}
	if len(idx.Mods) != 1 || idx.Mods[0].Name != "Good" {
		t.Fatalf("invalid entries should be dropped: %+v", idx.Mods)
	}
	// within 10 minutes: no new request
	now = now.Add(5 * time.Minute)
	if _, _, err := g.Index(context.Background()); err != nil || hits.Load() != 1 {
		t.Fatalf("should be cached: %v, %d requests", err, hits.Load())
	}
	// after 10 minutes with the server down: the copy from disk, offline
	now = now.Add(10 * time.Minute)
	fail.Store(true)
	g2 := &Gallery{URL: srv.URL, HTTP: srv.Client(), DiskPath: g.DiskPath, Now: func() time.Time { return now }}
	idx, st, err = g2.Index(context.Background())
	if err != nil || !st.Offline || st.Error == "" || len(idx.Mods) != 1 {
		t.Fatalf("offline: %v %+v %+v", err, st, idx)
	}
	// the same Gallery with an expired memory copy also falls back
	if _, st, err = g.Index(context.Background()); err != nil || !st.Offline {
		t.Fatalf("offline (memory): %v %+v", err, st)
	}
	// no copy at all and the server down: an error
	g3 := &Gallery{URL: srv.URL, HTTP: srv.Client(), DiskPath: filepath.Join(dir, "none", "g.json"), Now: g.Now}
	if _, _, err := g3.Index(context.Background()); err == nil {
		t.Fatal("expected an error with no copy")
	}
}

func TestGalleryURLFromEnv(t *testing.T) {
	t.Setenv("HOBSTACK_GALLERY_URL", "file:///x")
	if g := New(t.TempDir()); !strings.HasPrefix(g.URL, "https://raw.githubusercontent.com/") {
		t.Errorf("file:// should be ignored: %q", g.URL)
	}
	t.Setenv("HOBSTACK_GALLERY_URL", "http://127.0.0.1:1/i.json")
	if g := New(t.TempDir()); g.URL != "http://127.0.0.1:1/i.json" {
		t.Errorf("http should be accepted: %q", g.URL)
	}
}

func TestGalleryIndexReturnsCopy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(galleryJSON)) }))
	defer srv.Close()
	g := &Gallery{URL: srv.URL, HTTP: srv.Client(), Now: time.Now}
	a, _, _ := g.Index(context.Background())
	a.Mods[0].Name = "changed"
	b, _, _ := g.Index(context.Background())
	if b.Mods[0].Name != "Good" {
		t.Error("callers share the slice")
	}
}

// An index without a "mods" key still loads, with an empty (non-nil) mod list.
func TestParseIndexWithoutMods(t *testing.T) {
	idx, err := parseIndex([]byte(`{"schema":1,"packages":[{"repo":"o/a","path":"","name":"A"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if idx.Mods == nil || len(idx.Mods) != 0 {
		t.Fatalf("bad index %+v", idx)
	}
}

func TestParseSource(t *testing.T) {
	ok := map[string]Source{
		"owner/repo":                               {Repo: "owner/repo"},
		"owner/repo/sub/dir":                       {Repo: "owner/repo", Path: "sub/dir"},
		"https://github.com/owner/repo":            {Repo: "owner/repo"},
		"https://github.com/owner/repo/":           {Repo: "owner/repo"},
		"https://github.com/o/r/tree/main/sub/dir": {Repo: "o/r", Path: "sub/dir"},
		"https://github.com/o/r.git":               {Repo: "o/r"},
	}
	for in, want := range ok {
		got, err := ParseSource(in)
		if err != nil || got != want {
			t.Errorf("ParseSource(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"owner/repo/../x", "owner", "http://evil.com/a/b", "owner/repo/.git", "", "https://gitlab.com/a/b"} {
		if _, err := ParseSource(in); err == nil {
			t.Errorf("ParseSource(%q) should fail", in)
		}
	}
}
