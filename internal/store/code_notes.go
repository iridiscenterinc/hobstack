package store

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// relInside returns abs relative to dir, in "/" form ("" = dir itself), and false when abs is outside dir.
func relInside(dir, abs string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(abs))
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		return "", true
	}
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

// ResolveNotePath turns what the agent or the user wrote into a folder + relative path:
// an absolute path inside a folder, "<folder name>/<path>", or a path relative to the home folder.
func ResolveNotePath(folders []Folder, home Folder, raw string) (NotePath, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return NotePath{}, MemoryInputError{"paths: empty path"}
	}
	if filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") {
		// The deepest folder that contains it wins (folders can be nested).
		best, bestRel, found := Folder{}, "", false
		for _, f := range folders {
			rel, ok := relInside(f.Path, raw)
			if ok && (!found || len(f.Path) > len(best.Path)) {
				best, bestRel, found = f, rel, true
			}
		}
		if !found {
			return NotePath{}, MemoryInputError{fmt.Sprintf("paths: %q is outside the project's folders", raw)}
		}
		return NotePath{Folder: best.ID, Path: bestRel}, nil
	}
	clean := path.Clean(strings.ReplaceAll(raw, `\`, "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return NotePath{}, MemoryInputError{fmt.Sprintf("paths: %q leaves the folder", raw)}
	}
	if clean == "." {
		return NotePath{Folder: home.ID}, nil
	}
	// "<folder name>/<path>" only makes sense with several folders; with one, a first segment
	// equal to its name is a real subdirectory (e.g. folder "app" with a Laravel app/ inside).
	if len(folders) > 1 {
		first, rest, _ := strings.Cut(clean, "/")
		for _, f := range folders {
			if f.Name != first {
				continue
			}
			// Prefer the prefix reading, unless it points nowhere and the home-relative one exists.
			if exists(folders, NotePath{f.ID, rest}) || !exists(folders, NotePath{home.ID, clean}) {
				return NotePath{Folder: f.ID, Path: rest}, nil
			}
			break
		}
	}
	return NotePath{Folder: home.ID, Path: clean}, nil
}

func exists(folders []Folder, p NotePath) bool {
	abs, ok := NotePathAbs(folders, p)
	if !ok {
		return false
	}
	_, err := os.Stat(abs)
	return err == nil
}

// NotePathAbs is the path on disk; false when the folder does not exist anymore.
func NotePathAbs(folders []Folder, p NotePath) (string, bool) {
	for _, f := range folders {
		if f.ID == p.Folder {
			if p.Path == "" {
				return f.Path, true
			}
			return filepath.Join(f.Path, filepath.FromSlash(p.Path)), true
		}
	}
	return "", false
}

// NotePathLabel is how a path is shown: bare with one folder, "<folder>/<path>" with several.
func NotePathLabel(folders []Folder, p NotePath) string {
	if len(folders) <= 1 {
		return p.Path
	}
	for _, f := range folders {
		if f.ID == p.Folder {
			if p.Path == "" {
				return f.Name
			}
			return f.Name + "/" + p.Path
		}
	}
	return p.Path
}

// MissingNotePaths returns the paths that do not exist on disk (an unknown folder counts as missing).
func MissingNotePaths(folders []Folder, paths []NotePath) []NotePath {
	var out []NotePath
	for _, p := range paths {
		abs, ok := NotePathAbs(folders, p)
		if !ok {
			out = append(out, p)
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			out = append(out, p)
		}
	}
	return out
}

// ResolveNotePaths resolves and de-duplicates the paths of a note (max MaxNotePaths). A new path
// (not in keep, the note's existing ones) that is missing on disk is refused.
func (s *Store) ResolveNotePaths(projectID int64, home Folder, raw []string, keep []NotePath) ([]NotePath, error) {
	folders, err := s.ListFolders(projectID)
	if err != nil {
		return nil, err
	}
	seen := map[NotePath]bool{}
	var out []NotePath
	for _, r := range raw {
		p, err := ResolveNotePath(folders, home, r)
		if err != nil {
			return nil, err
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > MaxNotePaths {
		return nil, MemoryInputError{fmt.Sprintf("paths: at most %d files per note", MaxNotePaths)}
	}
	kept := map[NotePath]bool{}
	for _, k := range keep {
		kept[k] = true
	}
	var fresh []NotePath
	for _, p := range out {
		if !kept[p] {
			fresh = append(fresh, p)
		}
	}
	if missing := MissingNotePaths(folders, fresh); len(missing) > 0 {
		labels := make([]string, len(missing))
		for i, m := range missing {
			labels[i] = NotePathLabel(folders, m)
		}
		return nil, MemoryInputError{"paths: not found on disk: " + strings.Join(labels, ", ")}
	}
	return out, nil
}

// NoteCovers: does a note on `note` (a file, or a folder when Path is "") cover `file`?
func NoteCovers(note, file NotePath) bool {
	if note.Folder != file.Folder {
		return false
	}
	return note.Path == "" || note.Path == file.Path || strings.HasPrefix(file.Path, note.Path+"/")
}
