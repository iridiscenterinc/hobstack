package gallery

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const goodMod = `{"schema":1,"name":"Clock","slug":"clock","version":"0.2.0","author":"zed","description":"A clock",
 "permissions":["data","notify"],"places":["sidebar","command"],"preview":"shot.png"}`

// modsFake serves the search API (page 2 repeats o/clock), the commits API and raw files: a good mod
// and one whose mod.json is invalid (skipped).
func modsFake(t *testing.T, searchStatus int) *Builder {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/search/repositories", func(w http.ResponseWriter, r *http.Request) {
		if searchStatus != 200 {
			w.WriteHeader(searchStatus)
			return
		}
		if q := r.URL.Query().Get("q"); q != "topic:hobstack-mod" {
			t.Errorf("unexpected search %q", q)
		}
		switch r.URL.Query().Get("page") {
		case "1":
			fmt.Fprint(w, `{"items":[
			 {"full_name":"o/clock","default_branch":"main","stargazers_count":5,"pushed_at":"2026-12-03T10:00:00Z","created_at":"2026-01-01T10:00:00Z"},
			 {"full_name":"o/badmod","default_branch":"main","stargazers_count":9,"pushed_at":"2026-12-03T10:00:00Z"}]}`)
		case "2":
			fmt.Fprint(w, `{"items":[{"full_name":"o/clock","default_branch":"main","stargazers_count":8,"pushed_at":"2026-12-02T10:00:00Z"}]}`)
		default:
			fmt.Fprint(w, `{"items":[]}`)
		}
	})
	for repo, sha := range map[string]string{"o/clock": "c0ffee1234567", "o/badmod": "badbad1234567"} {
		mux.HandleFunc("/repos/"+repo+"/commits/main", func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				t.Errorf("missing token: %q", r.Header.Get("Authorization"))
			}
			fmt.Fprintf(w, `{"sha":%q}`, sha)
		})
	}
	mux.HandleFunc("/o/clock/c0ffee1234567/mod.json", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, goodMod) })
	mux.HandleFunc("/o/badmod/badbad1234567/mod.json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"schema":1,"name":"X","slug":"Bad Slug"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Builder{APIURL: srv.URL, RawURL: srv.URL, Token: "tok", HTTP: srv.Client(), Log: func(string, ...any) {}}
}

func TestIndexBuild(t *testing.T) {
	b := modsFake(t, 200)
	idx, err := b.Build(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if idx.Schema != 1 || len(idx.Mods) != 1 {
		t.Fatalf("want one mod, got %+v", idx)
	}
	mod := idx.Mods[0]
	// the first o/clock is kept (5 stars), not the repeat from page 2
	if mod.Kind != "mod" || mod.Repo != "o/clock" || mod.Slug != "clock" || mod.Name != "Clock" || mod.Version != "0.2.0" || mod.Author != "zed" ||
		mod.Stars != 5 || mod.Commit != "c0ffee1234567" || mod.Path != "" || mod.CreatedAt.IsZero() ||
		strings.Join(mod.Places, ",") != "sidebar,command" || strings.Join(mod.Permissions, ",") != "data,notify" ||
		mod.Preview != b.RawURL+"/o/clock/c0ffee1234567/shot.png" {
		t.Fatalf("bad mod entry %+v", mod)
	}
}

func TestIndexBuildRateLimit(t *testing.T) {
	if _, err := modsFake(t, http.StatusForbidden).Build(context.Background()); err == nil {
		t.Fatal("a failed search must fail the build (the old index stays)")
	}
}

func TestIndexBuildChanged(t *testing.T) {
	a := Index{Schema: 1, Generated: time.Now(), Mods: []IndexEntry{{Repo: "o/a", Stars: 1}}}
	b := Index{Schema: 1, Generated: time.Now().Add(time.Hour), Mods: []IndexEntry{{Repo: "o/a", Stars: 1}}}
	if IndexChanged(a, b) {
		t.Fatal("only generated differs: not changed")
	}
	b.Mods[0].Stars = 2
	if !IndexChanged(a, b) {
		t.Fatal("stars differ: changed")
	}
}
