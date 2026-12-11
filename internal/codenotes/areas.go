package codenotes

import (
	"path"
	"slices"
	"strings"

	"hobstack/internal/store"
)

// Area is a part of the code the init run should cover with at least one note: a module, a domain, a package.
type Area struct {
	Folder int64    `json:"folder"`
	Path   string   `json:"path"`   // relative to the folder; "" with Direct = the folder's top-level files
	Direct bool     `json:"direct"` // only the files right inside Path (its subfolders are areas of their own)
	Label  string   `json:"label"`  // as the run and the UI show it (the folder name first when there are several)
	Files  int      `json:"files"`  // code files in the area
	Notes  []string `json:"notes"`  // the code notes that cover it (their paths are the area or inside it)
}

const (
	areaMinFiles = 3   // fewer code files: too small to need a note of its own
	areaSplitAt  = 300 // a folder this big is split into its subfolders even when its name is not a container
	maxAreas     = 80  // the largest ones, if a project has more
)

// containers: folder names that only group the real parts (their subfolders are the areas).
var containers = map[string]bool{
	// not names that are also a real part (Services, components...): app/Domains/Services is one domain
	"app": true, "src": true, "lib": true, "internal": true, "pkg": true, "cmd": true, "apps": true, "packages": true,
	"modules": true, "Modules": true, "Domains": true, "domains": true, "Http": true,
}

// skipped: folders that are not part of the code that needs notes.
var skipped = map[string]bool{
	"tests": true, "test": true, "__tests__": true, "spec": true, "testdata": true, "fixtures": true,
	"vendor": true, "node_modules": true, "dist": true, "build": true, "lang": true, "locales": true, "docs": true,
}

var codeExts = map[string]bool{
	".go": true, ".php": true, ".js": true, ".mjs": true, ".ts": true, ".tsx": true, ".jsx": true, ".vue": true,
	".svelte": true, ".py": true, ".rb": true, ".java": true, ".kt": true, ".cs": true, ".rs": true, ".swift": true,
	".scala": true, ".ex": true, ".exs": true, ".c": true, ".cc": true, ".cpp": true, ".h": true, ".m": true, ".sql": true,
	".dart": true,
}

// isCode: a source file outside the skipped folders.
func isCode(rel string) bool {
	if !codeExts[strings.ToLower(path.Ext(rel))] {
		return false
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts[:len(parts)-1] {
		if skipped[p] || strings.HasPrefix(p, ".") {
			return false
		}
	}
	return true
}

// Areas splits each folder's code files into areas and marks the code notes that cover each one. A folder is split
// into its subfolders when it is the project folder itself, a container (app, src, Domains...) or very big; the files
// right inside a split folder form an area of their own when there are enough of them.
func Areas(folders []store.Folder, files map[int64][]string, notes []store.Memory) []Area {
	var out []Area
	for _, f := range folders {
		var code []string
		for _, rel := range files[f.ID] {
			if isCode(rel) {
				code = append(code, rel)
			}
		}
		out = append(out, split(f.ID, "", code, true)...)
	}
	if len(out) > maxAreas {
		slices.SortStableFunc(out, func(a, b Area) int { return b.Files - a.Files })
		out = out[:maxAreas]
	}
	byID := map[int64]store.Folder{}
	for _, f := range folders {
		byID[f.ID] = f
	}
	for i := range out {
		a := &out[i]
		a.Label = areaLabel(folders, byID[a.Folder], *a)
		for _, n := range notes {
			if n.Kind == store.MemoryKindCode && n.DeletedAt == nil && slices.ContainsFunc(n.Paths, a.covers) {
				a.Notes = append(a.Notes, n.Key)
			}
		}
	}
	slices.SortFunc(out, func(a, b Area) int { return strings.Compare(a.Label, b.Label) })
	return out
}

// split: the areas of dir, given the code files under it (paths relative to the folder).
func split(folder int64, dir string, files []string, root bool) []Area {
	if len(files) < areaMinFiles {
		return nil
	}
	if !root && !containers[path.Base(dir)] && len(files) < areaSplitAt {
		return []Area{{Folder: folder, Path: dir, Files: len(files)}}
	}
	sub := map[string][]string{}
	var direct int
	for _, rel := range files {
		rest := rel
		if dir != "" {
			rest = strings.TrimPrefix(rel, dir+"/")
		}
		name, _, nested := strings.Cut(rest, "/")
		if !nested {
			direct++
			continue
		}
		sub[name] = append(sub[name], rel)
	}
	if len(sub) == 0 { // nothing to split into
		return []Area{{Folder: folder, Path: dir, Files: len(files)}}
	}
	var out []Area
	if direct >= areaMinFiles {
		out = append(out, Area{Folder: folder, Path: dir, Direct: true, Files: direct})
	}
	for name, fs := range sub {
		out = append(out, split(folder, path.Join(dir, name), fs, false)...)
	}
	return out
}

// covers: the note path is the area or inside it (a broad note on a parent folder does not cover the parts).
func (a Area) covers(p store.NotePath) bool {
	if p.Folder != a.Folder {
		return false
	}
	if a.Direct {
		return p.Path == a.Path || path.Dir(p.Path) == dirOf(a.Path)
	}
	return p.Path == a.Path || strings.HasPrefix(p.Path, a.Path+"/")
}

// dirOf: path.Dir of a top-level file is ".".
func dirOf(dir string) string {
	if dir == "" {
		return "."
	}
	return dir
}

func areaLabel(folders []store.Folder, f store.Folder, a Area) string {
	p := a.Path
	if len(folders) > 1 {
		p = strings.TrimSuffix(f.Name+"/"+p, "/")
	}
	if a.Direct {
		if p == "" {
			return "(top-level files)"
		}
		return p + " (files directly inside)"
	}
	return p
}
