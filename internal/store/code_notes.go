package store

import (
	"database/sql"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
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

// NoteStaleness: why a code note may be out of date.
type NoteStaleness struct {
	Tasks   []string   `json:"tasks"`   // tasks ("T-12") accepted after the note was last confirmed that changed a covered file
	Missing []NotePath `json:"missing"` // paths of the note that are gone from disk
}

// Stale: there is something to report.
func (n NoteStaleness) Stale() bool { return len(n.Tasks) > 0 || len(n.Missing) > 0 }

// fileChangeKinds are the task_changes kinds that touch a file (command rows have no path).
const fileChangeKinds = `('create', 'update', 'edit', 'delete')`

// changePath resolves a task_changes path to a folder + relative path. A relative path is relative to the
// changing agent's folder (nil, or a folder that no longer exists = the first one); an absolute one goes to
// the deepest folder that contains it. False when it fits no folder.
func changePath(folders []Folder, agentFolder *int64, p string) (NotePath, bool) {
	if p == "" || len(folders) == 0 {
		return NotePath{}, false
	}
	if filepath.IsAbs(p) {
		best, bestRel, found := Folder{}, "", false
		for _, f := range folders {
			if rel, ok := relInside(f.Path, p); ok && (!found || len(f.Path) > len(best.Path)) {
				best, bestRel, found = f, rel, true
			}
		}
		return NotePath{Folder: best.ID, Path: bestRel}, found
	}
	clean := path.Clean(strings.ReplaceAll(p, `\`, "/"))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return NotePath{}, false
	}
	if clean == "." {
		clean = ""
	}
	home := folders[0].ID
	if agentFolder != nil {
		for _, f := range folders {
			if f.ID == *agentFolder {
				home = f.ID
			}
		}
	}
	return NotePath{Folder: home, Path: clean}, true
}

// CodeNoteStaleness reports, per code note (keyed by memory id), the tasks accepted after the note's
// confirmed_at that changed a file it covers, and its paths that no longer exist. The note's own task is
// not counted. Only Done, non-archived tasks count, at their latest acceptance time (as DiagramStaleness).
// Notes with nothing to report are left out.
func (s *Store) CodeNoteStaleness(projectID int64) (map[int64]NoteStaleness, error) {
	mem, err := s.ListMemory(projectID, false)
	if err != nil {
		return nil, err
	}
	folders, err := s.ListFolders(projectID)
	if err != nil {
		return nil, err
	}
	var notes []Memory
	var oldest time.Time
	for _, m := range mem {
		if m.Kind != MemoryKindCode {
			continue
		}
		notes = append(notes, m)
		if m.ConfirmedAt != nil && (oldest.IsZero() || m.ConfirmedAt.Before(oldest)) {
			oldest = *m.ConfirmedAt
		}
	}
	out := map[int64]NoteStaleness{}
	if len(notes) == 0 {
		return out, nil
	}

	// One row per file change of the Done tasks; the times are compared in Go (RFC3339Nano does not sort as text).
	rows, err := s.db.Query(`SELECT t.id, t.number, c.path, a.folder_id,
			COALESCE((SELECT MAX(e.created_at) FROM task_events e
				WHERE e.task_id = t.id AND e.kind IN ('accepted', 'user_accepted')), t.updated_at)
		FROM tasks t JOIN task_changes c ON c.task_id = t.id
		LEFT JOIN agents a ON a.id = c.agent_id
		WHERE t.project_id = ? AND t.status = ? AND c.kind IN `+fileChangeKinds+` AND c.path != ''`,
		projectID, StatusDone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type touch struct {
		taskID int64
		number int
		at     time.Time
		file   NotePath
	}
	var touches []touch
	for rows.Next() {
		var (
			id     int64
			number int
			p, at  string
			folder sql.NullInt64
		)
		if err := rows.Scan(&id, &number, &p, &folder, &at); err != nil {
			return nil, err
		}
		when := parseTime(at)
		if !when.After(oldest) {
			continue
		}
		var af *int64
		if folder.Valid {
			af = &folder.Int64
		}
		if file, ok := changePath(folders, af, p); ok {
			touches = append(touches, touch{id, number, when, file})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, n := range notes {
		st := NoteStaleness{Tasks: []string{}, Missing: MissingNotePaths(folders, n.Paths)}
		seen := map[int64]bool{}
		var numbers []int
		for _, t := range touches {
			if seen[t.taskID] || t.taskID == n.TaskID || n.ConfirmedAt == nil || !t.at.After(*n.ConfirmedAt) {
				continue
			}
			for _, np := range n.Paths {
				if NoteCovers(np, t.file) {
					seen[t.taskID] = true
					numbers = append(numbers, t.number)
					break
				}
			}
		}
		sort.Ints(numbers)
		for _, num := range numbers {
			st.Tasks = append(st.Tasks, fmt.Sprintf("T-%d", num))
		}
		if st.Stale() {
			out[n.ID] = st
		}
	}
	return out, nil
}

// TaskTouchedPaths returns the files changed (create / update / edit / delete) by the task, its parent
// and every task of the same thread, de-duplicated, in first-seen order.
func (s *Store) TaskTouchedPaths(taskID int64) ([]NotePath, error) {
	t, err := s.GetTask(taskID)
	if err != nil {
		return nil, err
	}
	folders, err := s.ListFolders(t.ProjectID)
	if err != nil {
		return nil, err
	}
	root := t.ID
	if t.ThreadID != nil {
		root = *t.ThreadID
	}
	var parent int64
	if t.ParentTaskID != nil {
		parent = *t.ParentTaskID
	}
	rows, err := s.db.Query(`SELECT c.path, a.folder_id FROM task_changes c
		JOIN tasks k ON k.id = c.task_id
		LEFT JOIN agents a ON a.id = c.agent_id
		WHERE k.project_id = ? AND k.status != ? AND c.kind IN `+fileChangeKinds+` AND c.path != ''
			AND (k.id = ? OR k.id = ? OR k.id = ? OR k.thread_id = ?)
		ORDER BY c.id`, t.ProjectID, StatusArchived, t.ID, parent, root, root)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[NotePath]bool{}
	out := []NotePath{}
	for rows.Next() {
		var (
			p      string
			folder sql.NullInt64
		)
		if err := rows.Scan(&p, &folder); err != nil {
			return nil, err
		}
		var af *int64
		if folder.Valid {
			af = &folder.Int64
		}
		if np, ok := changePath(folders, af, p); ok && !seen[np] {
			seen[np] = true
			out = append(out, np)
		}
	}
	return out, rows.Err()
}
