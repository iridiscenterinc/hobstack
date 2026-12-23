package web

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"hobstack/internal/devstate"
	"hobstack/internal/store"
	"hobstack/internal/team"
)

// The git and Docker actions of the status bar. Each is the user's own click: it does not go through the agents'
// command rules, but it is refused while an agent (any project) or a hook command works in the same checkout, and
// while it runs no agent starts there (team.HoldFolder).
const (
	gitActionTimeout = time.Minute
	outputTail       = 4 << 10
)

// tail4K keeps the last 4 KB of an action's output.
func tail4K(s string) string {
	if len(s) <= outputTail {
		return s
	}
	return "…" + s[len(s)-outputTail:]
}

// holdFolder starts an action on the folder's checkout; a 409 with the guard sentence when something works there.
func (s *Server) holdFolder(w http.ResponseWriter, f store.Folder) (func(), bool) {
	key := devstate.Toplevel(f.Path)
	release, err := s.team.HoldFolder(key, func() bool { return s.hookBusy(key) })
	var busy team.FolderBusyError
	if errors.As(err, &busy) {
		writeErr(w, http.StatusConflict, "An agent is working in "+f.Name+": wait until it finishes (or Stop it).")
		return nil, false
	}
	if err != nil {
		fail(w, err)
		return nil, false
	}
	return release, true
}

// actionDone logs the command, refreshes the bar and answers {ok, output, command}.
func (s *Server) actionDone(w http.ResponseWriter, p store.Project, f store.Folder, prog string, args []string, out string, err error) {
	cmd := prog + " " + devstate.CommandLine(args)[len("docker "):]
	if prog == "docker" {
		cmd = devstate.CommandLine(args)
	}
	log.Printf("devstate: project %d folder %s: %s", p.ID, f.Name, cmd)
	if err != nil {
		if out == "" {
			out = err.Error()
		}
		log.Printf("devstate: %s failed: %v", cmd, err)
	}
	s.devChanged(p.ID, f.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": err == nil, "output": tail4K(out), "command": cmd})
}

// POST /api/projects/{id}/git/{folder}/{action}: fetch | pull | push | switch {branch}.
func (s *Server) gitAction(w http.ResponseWriter, r *http.Request) {
	p, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := context.WithoutCancel(r.Context()) // a closed page does not kill a push halfway
	action := r.PathValue("action")
	st := devstate.ReadGit(ctx, f.Path)
	if !st.Repo {
		fail(w, badRequest("the folder is not a git repository"))
		return
	}
	var args []string
	switch action {
	case "fetch":
		// fetch only updates the remote's refs: allowed while agents work, no hold
		args = []string{"fetch", "--prune"}
		out, err := devstate.GitOutput(ctx, f.Path, gitActionTimeout, args...)
		c := s.devc()
		c.mu.Lock()
		c.fetched[devstate.Toplevel(f.Path)] = time.Now()
		c.mu.Unlock()
		s.actionDone(w, p, f, "git", args, out, err)
		return
	case "delete-branch":
		s.deleteBranch(w, r, ctx, p, f, st)
		return
	case "pull":
		args = []string{"pull", "--ff-only"}
	case "push":
		args = []string{"push"}
		if !st.HasUpstream {
			if st.Detached || !devstate.ValidName(st.Branch) {
				fail(w, badRequest("push needs a branch"))
				return
			}
			args = []string{"push", "-u", "origin", st.Branch}
		}
	case "switch":
		var body struct {
			Branch string `json:"branch"`
			Remote bool   `json:"remote"` // a remote branch (origin/x): checked out as a local branch tracking it
		}
		if err := decode(r, &body); err != nil {
			fail(w, err)
			return
		}
		list := devstate.Branches
		if body.Remote {
			list = devstate.RemoteBranches
		}
		bs, err := list(ctx, f.Path, st.Base)
		if err != nil {
			fail(w, err)
			return
		}
		// only a branch git listed, never a flag
		i := slices.IndexFunc(bs, func(b devstate.Branch) bool { return b.Name == body.Branch })
		if !devstate.ValidName(body.Branch) || i < 0 {
			fail(w, badRequest("unknown branch"))
			return
		}
		args = []string{"switch", body.Branch}
		if body.Remote {
			if bs[i].Local != "" {
				args = []string{"switch", bs[i].Local} // already here: its local branch
			} else {
				args = []string{"switch", "--track", body.Branch}
			}
		}
		if st.Changed > 0 {
			files := "files"
			if st.Changed == 1 {
				files = "file"
			}
			writeErr(w, http.StatusConflict, fmt.Sprintf("Commit or stash the %d changed %s first.", st.Changed, files))
			return
		}
	default:
		writeErr(w, http.StatusNotFound, "unknown action")
		return
	}
	release, ok := s.holdFolder(w, f)
	if !ok {
		return
	}
	defer release()
	out, err := devstate.GitOutput(ctx, f.Path, gitActionTimeout, args...)
	s.actionDone(w, p, f, "git", args, out, err)
}

// dockerBody: a selection (profileId, or files + composeProfiles + services); for stop / restart, services are the
// ones to act on (none = all) with the folder's active selection.
type dockerBody struct {
	ProfileID *int64   `json:"profileId"`
	Files     []string `json:"files"`
	Profiles  []string `json:"composeProfiles"`
	Services  []string `json:"services"`
}

// checkSelection: files only from the folder's compose files, services defined in them, names that are never flags.
func checkSelection(dir string, sel devstate.Selection) error {
	found := devstate.FindComposeFiles(dir)
	if len(sel.Files) == 0 {
		return badRequest("choose at least one compose file")
	}
	for _, f := range sel.Files {
		if !slices.ContainsFunc(found, func(c devstate.ComposeFile) bool { return c.Path == f }) {
			return badRequest("unknown compose file: " + f)
		}
	}
	for _, p := range sel.Profiles {
		if !devstate.ValidName(p) {
			return badRequest("invalid compose profile: " + p)
		}
	}
	defined := devstate.ServiceFiles(dir, sel.Files)
	for _, sv := range sel.Services {
		if _, ok := defined[sv]; !ok || !devstate.ValidName(sv) {
			return badRequest("unknown service: " + sv)
		}
	}
	return nil
}

// selectionOf resolves the body to a selection: a saved profile of the folder, the given files, else the active one
// (with the given services only, when there are any).
func (s *Server) selectionOf(ctx context.Context, f store.Folder, b dockerBody) (devstate.Selection, *int64, bool, error) {
	if b.ProfileID != nil {
		c, err := s.st.GetComposeProfile(*b.ProfileID)
		if err != nil || c.FolderID != f.ID {
			return devstate.Selection{}, nil, false, badRequest("unknown profile")
		}
		sel := devstate.Selection{Files: c.Files, Profiles: c.Profiles, Services: c.Services}
		return sel, &c.ID, true, checkSelection(f.Path, sel)
	}
	if len(b.Files) > 0 {
		sel := devstate.Selection{Files: b.Files, Profiles: b.Profiles, Services: b.Services}
		return sel, nil, true, checkSelection(f.Path, sel)
	}
	// the active selection; services given = only those (Start <one service>), the active profile stays
	sel, _ := s.activeSelection(ctx, f, devstate.FindComposeFiles(f.Path))
	if len(b.Services) > 0 {
		sel.Services = b.Services
		return sel, nil, false, checkSelection(f.Path, sel)
	}
	return sel, nil, false, nil
}

// POST /api/projects/{id}/docker/{folder}/{action}: up | stop | restart | stop-unchecked.
func (s *Server) dockerAction(w http.ResponseWriter, r *http.Request) {
	p, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	var b dockerBody
	if r.ContentLength != 0 {
		if err := decode(r, &b); err != nil {
			fail(w, err)
			return
		}
	}
	ctx := context.WithoutCancel(r.Context())
	action := r.PathValue("action")
	if !slices.Contains([]string{"up", "stop", "restart", "stop-unchecked"}, action) {
		writeErr(w, http.StatusNotFound, "unknown action")
		return
	}
	files := devstate.FindComposeFiles(f.Path)
	var runs [][]string // the commands, in order
	var activate func() error
	switch action {
	case "up", "stop-unchecked":
		sel, profileID, chosen, err := s.selectionOf(ctx, f, b)
		if err != nil {
			fail(w, err)
			return
		}
		parts := devstate.Parts(f.Path, sel)
		var main devstate.Selection // the main compose project (no file = only separate stacks)
		if len(parts) > 0 && !slices.ContainsFunc(files, func(c devstate.ComposeFile) bool {
			return c.Kind == "stack" && c.Path == parts[0].Files[0]
		}) {
			main = parts[0]
		}
		if action == "up" {
			// the main project, then each separate stack on its own (Parts' order)
			for _, part := range parts {
				runs = append(runs, devstate.UpArgs(part))
			}
			if len(runs) == 0 {
				fail(w, badRequest("choose a compose file first"))
				return
			}
			if chosen {
				activate = func() error { return s.st.SetActiveComposeProfile(f.ID, profileID) }
			}
		} else {
			if len(main.Services) == 0 || len(main.Files) == 0 {
				fail(w, badRequest("nothing is unchecked"))
				return
			}
			var unchecked []string
			for name := range devstate.ServiceFiles(f.Path, main.Files) {
				if !slices.Contains(main.Services, name) {
					unchecked = append(unchecked, name)
				}
			}
			slices.Sort(unchecked)
			if len(unchecked) == 0 {
				fail(w, badRequest("nothing is unchecked"))
				return
			}
			runs = append(runs, devstate.StopArgs(devstate.Selection{Files: main.Files, Profiles: main.Profiles}, unchecked))
		}
	default: // stop, restart: the active selection, the given services or all, compose project by project
		sel, _ := s.activeSelection(ctx, f, files)
		parts := devstate.Parts(f.Path, sel)
		if len(parts) == 0 {
			fail(w, badRequest("no compose file"))
			return
		}
		known := map[string]bool{}
		for _, part := range parts {
			// the given services this project defines; none given = all of it
			defined := devstate.ServiceFiles(f.Path, part.Files)
			var mine []string
			for _, sv := range b.Services {
				if _, ok := defined[sv]; ok {
					mine = append(mine, sv)
					known[sv] = true
				}
			}
			if len(b.Services) > 0 && len(mine) == 0 {
				continue
			}
			base := devstate.Selection{Files: part.Files, Profiles: part.Profiles}
			if action == "stop" {
				runs = append(runs, devstate.StopArgs(base, mine))
			} else {
				runs = append(runs, devstate.RestartArgs(base, mine))
			}
		}
		for _, sv := range b.Services {
			if !known[sv] || !devstate.ValidName(sv) {
				fail(w, badRequest("unknown service: "+sv))
				return
			}
		}
	}
	release, ok := s.holdFolder(w, f)
	if !ok {
		return
	}
	defer release()
	timeout := devstate.ReadTimeout
	if action == "up" {
		timeout = devstate.UpTimeout
	}
	var out string
	var lastArgs []string
	for _, args := range runs {
		o, err := devstate.DockerOutput(ctx, f.Path, timeout, args...)
		out += o
		lastArgs = args
		if err != nil {
			s.actionDone(w, p, f, "docker", args, out, err)
			return
		}
	}
	if activate != nil {
		if err := activate(); err != nil {
			log.Printf("devstate: active profile of folder %d: %v", f.ID, err)
		}
	}
	if len(runs) > 1 {
		lastArgs = runs[0]
	}
	s.actionDone(w, p, f, "docker", lastArgs, out, nil)
}

// profileBody is a compose profile as the picker sends it.
type profileBody struct {
	FolderID  int64    `json:"folderId"`
	Name      string   `json:"name"`
	Files     []string `json:"files"`
	Profiles  []string `json:"composeProfiles"`
	Services  []string `json:"services"`
	ForAgents bool     `json:"forAgents"`
}

func profileErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrComposeProfileName) {
		fail(w, badRequest(err.Error()))
		return
	}
	fail(w, err)
}

// GET /api/projects/{id}/compose-profiles
func (s *Server) listComposeProfiles(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	list, err := s.st.ListComposeProfiles(id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// folderOf: a folder of the project.
func folderOf(p store.Project, id int64) (store.Folder, bool) {
	for _, f := range p.Folders {
		if f.ID == id {
			return f, true
		}
	}
	return store.Folder{}, false
}

// POST /api/projects/{id}/compose-profiles
func (s *Server) createComposeProfile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	var b profileBody
	if err := decode(r, &b); err != nil {
		fail(w, err)
		return
	}
	p, err := s.st.GetProject(id)
	if err != nil {
		fail(w, err)
		return
	}
	f, ok := folderOf(p, b.FolderID)
	if !ok {
		fail(w, badRequest("unknown folder"))
		return
	}
	if err := checkSelection(f.Path, devstate.Selection{Files: b.Files, Profiles: b.Profiles, Services: b.Services}); err != nil {
		fail(w, err)
		return
	}
	c := store.ComposeProfile{ProjectID: p.ID, FolderID: f.ID, Name: b.Name, Files: b.Files, Profiles: b.Profiles, Services: b.Services, ForAgents: b.ForAgents}
	if err := s.st.CreateComposeProfile(&c); err != nil {
		profileErr(w, err)
		return
	}
	s.devChanged(p.ID, f.ID)
	writeJSON(w, http.StatusCreated, c)
}

// PUT /api/compose-profiles/{id}
func (s *Server) updateComposeProfile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	old, err := s.st.GetComposeProfile(id)
	if err != nil {
		fail(w, err)
		return
	}
	var b profileBody
	if err := decode(r, &b); err != nil {
		fail(w, err)
		return
	}
	p, err := s.st.GetProject(old.ProjectID)
	if err != nil {
		fail(w, err)
		return
	}
	f, _ := folderOf(p, old.FolderID)
	if err := checkSelection(f.Path, devstate.Selection{Files: b.Files, Profiles: b.Profiles, Services: b.Services}); err != nil {
		fail(w, err)
		return
	}
	c := old
	c.Name, c.Files, c.Profiles, c.Services, c.ForAgents = b.Name, b.Files, b.Profiles, b.Services, b.ForAgents
	if err := s.st.UpdateComposeProfile(c); err != nil {
		profileErr(w, err)
		return
	}
	s.devChanged(p.ID, f.ID)
	c, _ = s.st.GetComposeProfile(id)
	writeJSON(w, http.StatusOK, c)
}

// DELETE /api/compose-profiles/{id}
func (s *Server) deleteComposeProfile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	c, err := s.st.GetComposeProfile(id)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.st.DeleteComposeProfile(id); err != nil {
		fail(w, err)
		return
	}
	s.devChanged(c.ProjectID, c.FolderID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// PUT /api/projects/{id}/docker/{folder}/active {profileId | null}
func (s *Server) setActiveComposeProfile(w http.ResponseWriter, r *http.Request) {
	p, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	var b struct {
		ProfileID *int64 `json:"profileId"`
	}
	if err := decode(r, &b); err != nil {
		fail(w, err)
		return
	}
	if err := s.st.SetActiveComposeProfile(f.ID, b.ProfileID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, badRequest("unknown profile"))
			return
		}
		fail(w, err)
		return
	}
	s.devChanged(p.ID, f.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// deleteBranch: POST .../git/{folder}/delete-branch {branch, force}. Only a local branch git listed and not the
// current one. git branch -d refuses a branch with commits not merged: the answer then has notMerged, and the page
// asks again before sending force (-D). Only a ref changes, never the folder's files, so no hold (like fetch);
// git itself refuses a branch checked out in another worktree.
func (s *Server) deleteBranch(w http.ResponseWriter, r *http.Request, ctx context.Context, p store.Project, f store.Folder, st devstate.GitState) {
	var body struct {
		Branch string `json:"branch"`
		Force  bool   `json:"force"`
	}
	if err := decode(r, &body); err != nil {
		fail(w, err)
		return
	}
	bs, err := devstate.Branches(ctx, f.Path, st.Base)
	if err != nil {
		fail(w, err)
		return
	}
	i := slices.IndexFunc(bs, func(b devstate.Branch) bool { return b.Name == body.Branch })
	if !devstate.ValidName(body.Branch) || i < 0 {
		fail(w, badRequest("unknown branch"))
		return
	}
	if bs[i].Current {
		fail(w, badRequest("you are on "+body.Branch+": switch to another branch first"))
		return
	}
	flag := "-d"
	if body.Force {
		flag = "-D"
	}
	args := []string{"branch", flag, body.Branch}
	out, err := devstate.GitOutput(ctx, f.Path, gitActionTimeout, args...)
	if err != nil && !body.Force && strings.Contains(out, "not fully merged") {
		log.Printf("devstate: project %d folder %s: %s not merged, not deleted", p.ID, f.Name, body.Branch)
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "notMerged": true, "output": tail4K(out)})
		return
	}
	s.actionDone(w, p, f, "git", args, out, err)
}
