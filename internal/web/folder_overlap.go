package web

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"hobstack/internal/store"
)

// folderOverlap: GET /api/folder-overlap?path=...&project=<id to leave out> -> {projects: [{id, name, path, relation}]}:
// the other projects whose folder is this folder ("same"), holds it ("inside": the path is in their folder) or sits in
// it ("contains"). Only a warning in the wizard and the project form: two teams on the same files undo each other's
// work, but a second project on a folder can be on purpose (a review-only team), so nothing is refused.
func (s *Server) folderOverlap(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	except, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	out := []folderOverlapHit{}
	if raw == "" {
		writeJSON(w, http.StatusOK, map[string]any{"projects": out})
		return
	}
	path, err := expandHome(raw)
	if err != nil || !filepath.IsAbs(path) {
		writeJSON(w, http.StatusOK, map[string]any{"projects": out})
		return
	}
	projects, err := s.st.ListProjects()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": overlaps(projects, except, path)})
}

type folderOverlapHit struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Relation string `json:"relation"` // same | inside | contains
}

// overlaps: one hit per project (the closest relation: same first), in the list's order.
func overlaps(projects []store.Project, except int64, path string) []folderOverlapHit {
	path = filepath.Clean(path)
	out := []folderOverlapHit{}
	rank := map[string]int{"same": 0, "inside": 1, "contains": 2}
	for _, p := range projects {
		if p.ID == except {
			continue
		}
		var best *folderOverlapHit
		for _, f := range p.Folders {
			if f.Path == "" {
				continue
			}
			other := filepath.Clean(f.Path)
			rel := ""
			switch {
			case other == path:
				rel = "same"
			case strictlyIn(path, other):
				rel = "inside"
			case strictlyIn(other, path):
				rel = "contains"
			default:
				continue
			}
			if best == nil || rank[rel] < rank[best.Relation] {
				best = &folderOverlapHit{ID: p.ID, Name: p.Name, Path: other, Relation: rel}
			}
		}
		if best != nil {
			out = append(out, *best)
		}
	}
	return out
}

// strictlyIn: path is strictly inside dir
func strictlyIn(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && filepath.IsLocal(rel)
}
