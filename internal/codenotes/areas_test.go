package codenotes

import (
	"fmt"
	"slices"
	"testing"

	"hobstack/internal/store"
)

func many(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s/f%d.php", prefix, i)
	}
	return out
}

func areaPaths(as []Area) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Label)
	}
	return out
}

// a big folder is split down to its parts; small ones and non-code files stay out
func TestAreasSplitBigFolders(t *testing.T) {
	var files []string
	files = append(files, many("app/Domains/Awb", 150)...)
	files = append(files, many("app/Domains/Lockers", 20)...)
	files = append(files, many("app/Domains/Tiny", 2)...) // under the minimum: trivial
	files = append(files, many("app/Models", 13)...)
	files = append(files, many("app/Domains/Services/Actions", 4)...) // a domain named Services stays one area
	files = append(files, many("app/Domains/Services/Models", 4)...)
	files = append(files, many("config", 26)...)
	files = append(files, many("tests/Feature", 40)...) // tests are not areas
	files = append(files, "README.md", "public/logo.png", "composer.json")
	folders := []store.Folder{{ID: 1, Name: "api", Path: "/srv/api"}}
	got := Areas(folders, map[int64][]string{1: files}, nil)
	want := []string{"app/Domains/Awb", "app/Domains/Lockers", "app/Domains/Services", "app/Models", "config"}
	if !slices.Equal(areaPaths(got), want) {
		t.Fatalf("areas = %v, want %v", areaPaths(got), want)
	}
	if got[0].Files != 150 {
		t.Fatalf("Awb files = %d", got[0].Files)
	}
}

// an area is covered by a note whose path is the area or inside it; a broad note above it does not count
func TestAreasCoverage(t *testing.T) {
	var files []string
	files = append(files, many("app/Domains/Awb", 150)...)
	files = append(files, many("app/Domains/Lockers", 20)...)
	files = append(files, many("app/Domains/Orders", 20)...)
	folders := []store.Folder{{ID: 1, Name: "api", Path: "/srv/api"}}
	notes := []store.Memory{
		{Key: "awb.flow", Kind: store.MemoryKindCode, Paths: []store.NotePath{{Folder: 1, Path: "app/Domains/Awb/Actions/X.php"}}},
		{Key: "arch", Kind: store.MemoryKindCode, Paths: []store.NotePath{{Folder: 1, Path: "app/Domains"}}},
		{Key: "lockers.rule", Kind: store.MemoryKindRule, Paths: []store.NotePath{{Folder: 1, Path: "app/Domains/Lockers"}}},
	}
	got := Areas(folders, map[int64][]string{1: files}, notes)
	cover := map[string][]string{}
	for _, a := range got {
		cover[a.Label] = a.Notes
	}
	if !slices.Equal(cover["app/Domains/Awb"], []string{"awb.flow"}) || len(cover["app/Domains/Lockers"]) != 0 || len(cover["app/Domains/Orders"]) != 0 {
		t.Fatalf("coverage = %v", cover)
	}
}

// several folders: labels carry the folder name, notes match only their own folder
func TestAreasSeveralFolders(t *testing.T) {
	folders := []store.Folder{{ID: 1, Name: "api", Path: "/a"}, {ID: 2, Name: "web", Path: "/w"}}
	files := map[int64][]string{1: many("src/billing", 10), 2: many("src/billing", 10)}
	notes := []store.Memory{{Key: "web.billing", Kind: store.MemoryKindCode, Paths: []store.NotePath{{Folder: 2, Path: "src/billing"}}}}
	got := Areas(folders, files, notes)
	if !slices.Equal(areaPaths(got), []string{"api/src/billing", "web/src/billing"}) {
		t.Fatalf("areas = %v", areaPaths(got))
	}
	if len(got[0].Notes) != 0 || len(got[1].Notes) != 1 {
		t.Fatalf("coverage = %+v", got)
	}
}

// the files right inside a folder that is split make their own area
func TestAreasDirectFiles(t *testing.T) {
	var files []string
	files = append(files, many("internal/team", 150)...)
	files = append(files, many("internal/store", 120)...)
	files = append(files, "main.go", "config.go", "server.go", "run.go")
	got := Areas([]store.Folder{{ID: 1, Name: "x", Path: "/x"}}, map[int64][]string{1: files},
		[]store.Memory{{Key: "boot", Kind: store.MemoryKindCode, Paths: []store.NotePath{{Folder: 1, Path: "main.go"}}}})
	if !slices.Equal(areaPaths(got), []string{"(top-level files)", "internal/store", "internal/team"}) {
		t.Fatalf("areas = %v", areaPaths(got))
	}
	if !slices.Equal(got[0].Notes, []string{"boot"}) {
		t.Fatalf("top-level coverage = %+v", got[0])
	}
}
