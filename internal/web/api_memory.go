package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"hobstack/internal/codenotes"
	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// The project memory API (the Memory tab). The user can also change locked entries.
// Spec: docs/superpowers/specs/2026-11-27-hobstack-project-memory-design.md

// userMemory: the author of the writes made from the UI.
func userMemory(key, summary, body string, taskID int64) store.MemoryWrite {
	return store.MemoryWrite{Key: key, Summary: summary, Body: body, AuthorName: store.UserFileAuthor, TaskID: taskID}
}

// memoryFail: the memory errors with the matching code, the rest through fail.
func memoryFail(w http.ResponseWriter, err error) {
	var in store.MemoryInputError
	var kind store.MemoryKindError
	switch {
	case errors.As(err, &in):
		writeErr(w, http.StatusBadRequest, in.Error())
	case errors.Is(err, store.ErrMemoryExists):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.As(err, &kind):
		writeErr(w, http.StatusBadRequest, kind.Error())
	case errors.Is(err, store.ErrMemoryFull), errors.Is(err, store.ErrCodeNotesFull):
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		fail(w, err)
	}
}

// memoryOf reads the entry from {id}; on error it has already answered.
func (s *Server) memoryOf(w http.ResponseWriter, r *http.Request) (store.Memory, bool) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return store.Memory{}, false
	}
	m, err := s.st.GetMemory(id)
	if err != nil {
		fail(w, err)
		return m, false
	}
	return m, true
}

func (s *Server) memoryChanged(m store.Memory) {
	s.hub.Publish(m.ProjectID, "memory", map[string]int64{"id": m.ID})
}

// GET /api/projects/{id}/memory[?deleted=1]
func (s *Server) listMemory(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	list, err := s.st.ListMemory(pid, r.URL.Query().Get("deleted") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	folders, err := s.st.ListFolders(pid)
	if err != nil {
		fail(w, err)
		return
	}
	stale, err := s.st.CodeNoteStaleness(pid)
	if err != nil {
		fail(w, err)
		return
	}
	// inIndex: the entry appears in the index in the agents' turn (only the active rules; the index
	// position counts rules only)
	type staleView struct {
		Tasks         []string `json:"tasks"`
		MissingLabels []string `json:"missingLabels"`
	}
	type row struct {
		store.Memory
		InIndex    bool       `json:"inIndex"`
		PathLabels []string   `json:"pathLabels"`
		Stale      *staleView `json:"stale"`
	}
	shown := 0
	if r.URL.Query().Get("deleted") != "1" {
		shown = prompt.MemoryIndexShown(list)
	}
	rows := make([]row, len(list))
	rules := 0
	for i, m := range list {
		rows[i] = row{Memory: m, PathLabels: []string{}}
		if m.Kind != store.MemoryKindCode {
			rows[i].InIndex = rules < shown
			rules++
			continue
		}
		for _, p := range m.Paths {
			rows[i].PathLabels = append(rows[i].PathLabels, store.NotePathLabel(folders, p))
		}
		if st, ok := stale[m.ID]; ok && st.Stale() {
			v := &staleView{Tasks: st.Tasks, MissingLabels: []string{}}
			if v.Tasks == nil {
				v.Tasks = []string{}
			}
			for _, p := range st.Missing {
				v.MissingLabels = append(v.MissingLabels, store.NotePathLabel(folders, p))
			}
			rows[i].Stale = v
		}
	}
	writeJSON(w, http.StatusOK, rows)
}

// apiPath is a path as the UI sends it: the folder id and the path inside it.
type apiPath struct {
	Folder int64  `json:"folder"`
	Path   string `json:"path"`
}

// resolveAPIPaths turns the UI's paths into the note's: each becomes an absolute path (an unknown folder
// is a 400) and goes through the one resolver, with the project's first folder as home.
func (s *Server) resolveAPIPaths(projectID int64, in []apiPath, keep []store.NotePath) ([]store.NotePath, error) {
	folders, err := s.st.ListFolders(projectID)
	if err != nil {
		return nil, err
	}
	if len(folders) == 0 {
		return nil, store.MemoryInputError{Msg: "the project has no folder"}
	}
	raw := make([]string, 0, len(in))
	for _, p := range in {
		abs, ok := store.NotePathAbs(folders, store.NotePath{Folder: p.Folder, Path: p.Path})
		if !ok {
			return nil, store.MemoryInputError{Msg: fmt.Sprintf("paths: unknown folder %d", p.Folder)}
		}
		raw = append(raw, abs)
	}
	return s.st.ResolveNotePaths(projectID, folders[0], raw, keep)
}

// POST /api/projects/{id}/memory {key, summary, body, locked, ttlDays}
func (s *Server) createMemory(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var in struct {
		Key, Summary, Body string
		Locked             bool
		TTLDays            *int      `json:"ttlDays"` // 0 / absent = permanent; 1-90 days
		Kind               string    `json:"kind"`    // "" = a rule
		Paths              []apiPath `json:"paths"`   // code notes: the files
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	mw := userMemory(in.Key, in.Summary, in.Body, 0)
	mw.TTLDays = in.TTLDays
	mw.Kind = in.Kind
	if in.Kind == store.MemoryKindCode {
		if mw.Paths, err = s.resolveAPIPaths(pid, in.Paths, nil); err != nil {
			memoryFail(w, err)
			return
		}
	}
	m, err := s.st.CreateMemory(pid, mw, in.Locked)
	if err != nil {
		memoryFail(w, err)
		return
	}
	s.memoryChanged(m)
	writeJSON(w, http.StatusCreated, m)
}

// PUT /api/memory/{id} {summary, body, ttlDays}: the key does not change; the entry's task stays;
// without ttlDays the expiry stays as it was.
func (s *Server) updateMemory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	var in struct {
		Summary, Body string
		TTLDays       *int       `json:"ttlDays"`
		Paths         *[]apiPath `json:"paths"` // absent = keep (code notes)
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if m.DeletedAt != nil {
		writeErr(w, http.StatusConflict, "restore the entry before editing it")
		return
	}
	mw := userMemory(m.Key, in.Summary, in.Body, m.TaskID)
	mw.TTLDays = in.TTLDays
	mw.Kind = m.Kind
	if in.Paths != nil {
		if m.Kind != store.MemoryKindCode {
			writeErr(w, http.StatusBadRequest, "only code notes have paths")
			return
		}
		var err error
		if mw.Paths, err = s.resolveAPIPaths(m.ProjectID, *in.Paths, m.Paths); err != nil {
			memoryFail(w, err)
			return
		}
	}
	m, _, _, err := s.st.SetMemory(m.ProjectID, mw, true)
	if err != nil {
		memoryFail(w, err)
		return
	}
	s.memoryChanged(m)
	writeJSON(w, http.StatusOK, m)
}

// PUT /api/memory/{id}/lock {locked}
func (s *Server) lockMemory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	var in struct{ Locked bool }
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if m.DeletedAt != nil {
		writeErr(w, http.StatusConflict, "the entry is deleted")
		return
	}
	if err := s.st.LockMemory(m.ID, in.Locked); err != nil {
		fail(w, err)
		return
	}
	s.memoryChanged(m)
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/memory/{id}
func (s *Server) deleteMemory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	if err := s.st.ForgetMemory(m.ID, userMemory("", "", "", 0), "", true); err != nil {
		fail(w, err)
		return
	}
	s.memoryChanged(m)
	w.WriteHeader(http.StatusNoContent)
}

// POST /api/memory/{id}/restore
func (s *Server) restoreMemory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	if err := s.st.RestoreMemory(m.ID, userMemory("", "", "", 0)); err != nil {
		memoryFail(w, err)
		return
	}
	s.memoryChanged(m)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/memory/{id}/history
func (s *Server) memoryHistory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	h, err := s.st.MemoryHistory(m.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if h == nil {
		h = []store.MemoryVersion{}
	}
	writeJSON(w, http.StatusOK, h)
}

// POST /api/memory/{id}/confirm: the note was checked and is still right (code notes only).
func (s *Server) confirmMemory(w http.ResponseWriter, r *http.Request) {
	m, ok := s.memoryOf(w, r)
	if !ok {
		return
	}
	if err := s.st.ConfirmMemory(m.ID, userMemory("", "", "", 0)); err != nil {
		memoryFail(w, err)
		return
	}
	s.memoryChanged(m)
	m, err := s.st.GetMemory(m.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// GET /api/projects/{id}/memory/map: the init run's state and the last result.
func (s *Server) getMemoryMap(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	last, err := s.st.GetNotesRun(pid)
	if err != nil {
		fail(w, err)
		return
	}
	var status codenotes.Status
	if s.codeNotes != nil {
		status = s.codeNotes.Status(pid)
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "last": last})
}

// autoMapCode starts the init run on a project just created, when its folders hold code (the same code areas the run
// is asked to cover). Runs in the background: listing a big folder takes a moment and the create request does not wait.
func (s *Server) autoMapCode(p store.Project) {
	if s.codeNotes == nil {
		return
	}
	go func() {
		files := s.folderFiles(p.Folders)
		if len(codenotes.Areas(p.Folders, files, nil)) == 0 {
			return // an empty or new folder: nothing to map yet
		}
		env, err := s.projectEnv(p.ID)
		if err != nil {
			log.Printf("code notes for new project %d: %v", p.ID, err)
			return
		}
		in := codenotes.Input{ProjectID: p.ID, Name: p.Name, Goal: p.Goal, Folders: p.Folders, Env: env, Files: files}
		if _, err := s.codeNotes.Start(in); err != nil && !errors.Is(err, codenotes.ErrBusy) {
			log.Printf("code notes for new project %d: %v", p.ID, err)
		}
	}()
}

// folderFiles: each folder's file list for the code areas (a folder that cannot be listed has no areas).
func (s *Server) folderFiles(folders []store.Folder) map[int64][]string {
	files := map[int64][]string{}
	for _, f := range folders {
		if list, err := s.codeCache.Files(f.Path); err == nil {
			files[f.ID] = list
		}
	}
	return files
}

// POST /api/projects/{id}/memory/map: starts the init run (202; 409 when one is running).
func (s *Server) startMemoryMap(w http.ResponseWriter, r *http.Request) {
	if s.codeNotes == nil {
		writeErr(w, http.StatusServiceUnavailable, "mapping the code is not available")
		return
	}
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	p, err := s.st.GetProject(pid)
	if err != nil {
		fail(w, err)
		return
	}
	env, err := s.projectEnv(pid)
	if err != nil {
		fail(w, err)
		return
	}
	st, err := s.codeNotes.Start(codenotes.Input{ProjectID: pid, Name: p.Name, Goal: p.Goal, Folders: p.Folders, Env: env,
		Files: s.folderFiles(p.Folders)})
	switch {
	case errors.Is(err, codenotes.ErrBusy):
		writeErr(w, http.StatusConflict, err.Error())
	case err != nil:
		writeErr(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusAccepted, st)
	}
}

// POST /api/projects/{id}/memory/map/stop
func (s *Server) stopMemoryMap(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if s.codeNotes != nil {
		_ = s.codeNotes.Stop(pid) // an already finished run is not an error
	}
	w.WriteHeader(http.StatusNoContent)
}
