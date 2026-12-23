package web

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"hobstack/internal/devstate"
	"hobstack/internal/store"
)

// The git and Docker status bar: each project folder's state, read through the user's git / docker CLIs
// (internal/devstate). The summary is cached per folder for devTTL; the panels' details are read when opened.
const (
	devTTL          = 5 * time.Second
	autoFetchAfter  = 10 * time.Minute
	defaultLogLines = 200
	maxLogLines     = 1000
)

// devCache keeps the folders' summaries (by folder path), the daemon state and when each checkout was last fetched.
type devCache struct {
	mu       sync.Mutex
	entries  map[string]devEntry
	daemon   devstate.DockerState
	daemonAt time.Time
	fetched  map[string]time.Time  // checkout -> last fetch (by the user or the panel)
	config   *devstate.ConfigCache // `docker compose config` answers, kept until the compose files change
}

type devEntry struct {
	at time.Time
	v  folderDev
}

// folderDev is one folder's segment of the bar.
type folderDev struct {
	ID     int64              `json:"id"`
	Name   string             `json:"name"`
	Git    *devstate.GitState `json:"git"`
	Docker *dockerSummary     `json:"docker"`
	Busy   string             `json:"busy"` // the guard sentence; "" = actions allowed
}

type dockerSummary struct {
	State   string     `json:"state"` // running | down | missing | compose_v1
	Profile profileRef `json:"profile"`
	Project string     `json:"project"`
	Running int        `json:"running"`
	Stopped int        `json:"stopped"`
	Error   string     `json:"error"`
}

// profileRef: the folder's active profile; ID nil = the unsaved default selection.
type profileRef struct {
	ID   *int64 `json:"id"`
	Name string `json:"name"`
}

func (s *Server) devc() *devCache {
	s.devOnce.Do(func() {
		s.dev = &devCache{entries: map[string]devEntry{}, fetched: map[string]time.Time{}, config: devstate.NewConfigCache()}
	})
	return s.dev
}

// daemon is docker's state, cached like the summaries.
func (s *Server) daemon(ctx context.Context) devstate.DockerState {
	c := s.devc()
	c.mu.Lock()
	if time.Since(c.daemonAt) < devTTL {
		d := c.daemon
		c.mu.Unlock()
		return d
	}
	c.mu.Unlock()
	d := devstate.ReadDaemon(ctx)
	c.mu.Lock()
	c.daemon, c.daemonAt = d, time.Now()
	c.mu.Unlock()
	return d
}

// busyText is the guard: the sentence that refuses actions while an agent (any project) or a hook command works
// in the folder's checkout; "" = allowed.
func (s *Server) busyText(f store.Folder) string {
	key := devstate.Toplevel(f.Path)
	_, working := s.team.WorkingIn(key)
	if !working && s.hookBusy(key) {
		working = true
	}
	if !working {
		return ""
	}
	return "An agent is working in " + f.Name + ": wait until it finishes (or Stop it)."
}

// hookBusy: a project hook command runs in the checkout.
func (s *Server) hookBusy(key string) bool {
	if s.hooks == nil {
		return false
	}
	return slices.ContainsFunc(s.hooks.RunningDirs(), func(d string) bool { return devstate.SameCheckout(d, key) })
}

// activeSelection: the folder's active profile, else the default proposal.
func (s *Server) activeSelection(ctx context.Context, f store.Folder, files []devstate.ComposeFile) (devstate.Selection, profileRef) {
	if f.ComposeProfileID != nil {
		if c, err := s.st.GetComposeProfile(*f.ComposeProfileID); err == nil {
			id := c.ID
			return devstate.Selection{Files: c.Files, Profiles: c.Profiles, Services: c.Services}, profileRef{ID: &id, Name: c.Name}
		}
	}
	return devstate.DefaultSelection(f.Path, files, devstate.RunningFiles(ctx, f.Path)), profileRef{Name: "Default"}
}

// summarize reads one folder's segment (no cache).
func (s *Server) summarize(ctx context.Context, f store.Folder) folderDev {
	v := folderDev{ID: f.ID, Name: f.Name}
	if g := devstate.ReadGit(ctx, f.Path); g.Repo {
		v.Git = &g
	}
	if files := devstate.FindComposeFiles(f.Path); len(files) > 0 {
		d := &dockerSummary{}
		v.Docker = d
		dm := s.daemon(ctx)
		d.State = dm.State
		if dm.State == "running" {
			sel, ref := s.activeSelection(ctx, f, files)
			d.Profile = ref
			// the main compose project and each separate stack, counted together
			for _, part := range devstate.Parts(f.Path, sel) {
				project, _, _, err := s.devc().config.Get(ctx, f.Path, part)
				if err != nil {
					if d.Error == "" {
						d.Error = err.Error()
					}
					continue
				}
				if d.Project == "" {
					d.Project = project
				}
				ps, err := devstate.ComposePS(ctx, f.Path, project)
				if err != nil && d.Error == "" {
					d.Error = err.Error()
				}
				for _, c := range ps {
					if c.State == "running" || c.State == "restarting" {
						d.Running++
					} else {
						d.Stopped++
					}
				}
			}
		}
	}
	v.Busy = s.busyText(f)
	return v
}

// folderSummary: the cached segment, read again after devTTL.
func (s *Server) folderSummary(ctx context.Context, f store.Folder) folderDev {
	c := s.devc()
	c.mu.Lock()
	e, ok := c.entries[f.Path]
	c.mu.Unlock()
	if ok && time.Since(e.at) < devTTL {
		v := e.v
		v.ID, v.Name, v.Busy = f.ID, f.Name, s.busyText(f) // the guard is always current
		return v
	}
	v := s.summarize(ctx, f)
	c.mu.Lock()
	c.entries[f.Path] = devEntry{at: time.Now(), v: v}
	c.mu.Unlock()
	return v
}

// GET /api/projects/{id}/devstate: every folder's segment (in parallel; no file lists, no logs).
func (s *Server) getDevstate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	p, err := s.st.GetProject(id)
	if err != nil {
		fail(w, err)
		return
	}
	out := make([]folderDev, len(p.Folders))
	var wg sync.WaitGroup
	for i, f := range p.Folders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = s.folderSummary(r.Context(), f)
		}()
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"folders": out})
}

// devFolder reads the project and the {folder} of the path (a folder of another project = not found).
func (s *Server) devFolder(r *http.Request) (store.Project, store.Folder, error) {
	id, err := pathID(r)
	if err != nil {
		return store.Project{}, store.Folder{}, err
	}
	fid, err := strconv.ParseInt(r.PathValue("folder"), 10, 64)
	if err != nil {
		return store.Project{}, store.Folder{}, badRequest("invalid folder")
	}
	p, err := s.st.GetProject(id)
	if err != nil {
		return p, store.Folder{}, err
	}
	for _, f := range p.Folders {
		if f.ID == fid {
			return p, f, nil
		}
	}
	return p, store.Folder{}, store.ErrNotFound
}

// branchView is a local branch with who worked on it last.
type branchView struct {
	devstate.Branch
	Agent   string    `json:"agent"` // the latest run's agent, else the last commit's author
	TaskID  *int64    `json:"taskId"`
	TaskRef string    `json:"taskRef"`
	Last    time.Time `json:"last"`
}

// GET /api/projects/{id}/git/{folder}: the Git panel.
func (s *Server) getGitDetail(w http.ResponseWriter, r *http.Request) {
	p, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	st := devstate.ReadGit(ctx, f.Path)
	out := map[string]any{"state": st, "branches": []branchView{}, "remotes": []devstate.Branch{}, "changes": map[string]any{"files": []devstate.FileChange{}, "total": 0},
		"busy": s.busyText(f)}
	if !st.Repo {
		writeJSON(w, http.StatusOK, out)
		return
	}
	// the branches, the changed files and the remote branches are independent reads: in parallel (each is a few
	// git commands of 10-20 ms, which added up to half a second one after another)
	var (
		wg      sync.WaitGroup
		files   []devstate.FileChange
		total   int
		remotes []devstate.Branch
		remErr  error
		chErr   error
	)
	wg.Add(2)
	go func() { defer wg.Done(); files, total, chErr = devstate.Changes(ctx, f.Path) }()
	go func() { defer wg.Done(); remotes, remErr = devstate.RemoteBranches(ctx, f.Path) }()
	bs, err := devstate.Branches(ctx, f.Path)
	if err != nil {
		log.Printf("devstate: branches of %s: %v", f.Path, err)
	}
	names := make([]string, len(bs))
	for i, b := range bs {
		names[i] = b.Name
	}
	runs, err := s.st.LatestRunsOnBranches(f.Path, names)
	wg.Wait()
	if err != nil {
		fail(w, err)
		return
	}
	views := make([]branchView, len(bs))
	for i, b := range bs {
		v := branchView{Branch: b, Agent: b.Author, Last: b.When}
		if run, ok := runs[b.Name]; ok {
			v.Agent, v.TaskID, v.TaskRef = run.AgentName, run.TaskID, run.TaskRef
			if run.EndedAt.After(v.Last) {
				v.Last = run.EndedAt
			}
		}
		views[i] = v
	}
	if chErr != nil {
		files = []devstate.FileChange{}
	}
	out["branches"], out["changes"] = views, map[string]any{"files": files, "total": total}
	// the remote branches, as of the last fetch (the Remote tab)
	if remErr == nil {
		out["remotes"] = remotes
	}
	key := devstate.Toplevel(f.Path)
	c := s.devc()
	c.mu.Lock()
	last := c.fetched[key]
	stale := st.HasUpstream && time.Since(last) > autoFetchAfter
	if stale {
		c.fetched[key] = time.Now()
	}
	c.mu.Unlock()
	if !last.IsZero() {
		out["lastFetch"] = last
	}
	// the remote's refs once in a while, in the background (fetch only touches remote refs: no guard)
	if stale {
		go func() {
			if _, err := devstate.Git(context.Background(), f.Path, time.Minute, "fetch", "--quiet"); err != nil {
				log.Printf("devstate: background fetch in %s: %v", f.Path, err)
				return
			}
			s.devChanged(p.ID, f.ID)
		}()
	}
	writeJSON(w, http.StatusOK, out)
}

// lastLineView: the last log line of a stopped service.
type lastLineView struct {
	Service  string    `json:"service"`
	Line     string    `json:"line"`
	ExitCode int       `json:"exitCode"`
	Since    time.Time `json:"since"`
}

type stackView struct {
	File    string `json:"file"`
	Command string `json:"command"`
}

// GET /api/projects/{id}/docker/{folder}: the Docker panel and the profile picker.
func (s *Server) getDockerDetail(w http.ResponseWriter, r *http.Request) {
	_, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	files := devstate.FindComposeFiles(f.Path)
	saved, err := s.folderProfiles(f)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"daemon": s.daemon(ctx), "files": files, "services": []devstate.Service{}, "profiles": []string{},
		"saved": saved, "activeId": f.ComposeProfileID, "stacks": []stackView{}, "lastLine": nil, "error": "", "busy": s.busyText(f)}
	if len(files) == 0 {
		writeJSON(w, http.StatusOK, out)
		return
	}
	sel, ref := s.activeSelection(ctx, f, files)
	out["selection"], out["profile"] = sel, ref
	// the services each file defines (the picker lists the services of any combination of files)
	perFile := map[string][]string{}
	for _, cf := range files {
		names := []string{}
		for name := range devstate.ServiceFiles(f.Path, []string{cf.Path}) {
			names = append(names, name)
		}
		slices.Sort(names)
		perFile[cf.Path] = names
	}
	out["fileServices"] = perFile
	// one command per compose project (the main files, then each separate stack), a line each
	var upLines, stopLines []string
	for _, part := range devstate.Parts(f.Path, sel) {
		upLines = append(upLines, devstate.CommandLine(devstate.UpArgs(part)))
		stopLines = append(stopLines, devstate.CommandLine(devstate.StopArgs(devstate.Selection{Files: part.Files, Profiles: part.Profiles}, part.Services)))
	}
	out["command"], out["stopCommand"] = strings.Join(upLines, "\n"), strings.Join(stopLines, "\n")
	stacks := []stackView{}
	for _, cf := range files {
		if cf.Kind == "stack" {
			stacks = append(stacks, stackView{File: cf.Path, Command: devstate.CommandLine(devstate.UpArgs(devstate.Selection{Files: []string{cf.Path}}))})
		}
	}
	out["stacks"] = stacks
	if s.daemon(ctx).State != "running" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	// the main compose project and each separate stack: their services one after the other
	var services []devstate.Service
	partOf := map[string]devstate.Selection{} // service -> the part that defines it (for its logs)
	var errs []string
	for i, part := range devstate.Parts(f.Path, sel) {
		project, defined, profiles, err := s.devc().config.Get(ctx, f.Path, part)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if i == 0 {
			out["profiles"], out["project"] = profiles, project
		}
		ps, err := devstate.ComposePS(ctx, f.Path, project)
		if err != nil {
			errs = append(errs, err.Error())
		}
		for _, sv := range mergeServices(defined, ps) {
			if _, dup := partOf[sv.Name]; !dup {
				partOf[sv.Name] = part
				services = append(services, sv)
			}
		}
	}
	if len(errs) > 0 {
		out["error"] = errs[0]
	}
	if services == nil {
		services = []devstate.Service{}
	}
	out["services"] = services
	// the first stopped service with an error exit (else any stopped one): its last log line
	var stopped *devstate.Service
	for i, sv := range services {
		if sv.State == "exited" || sv.State == "dead" {
			if stopped == nil || (stopped.ExitCode == 0 && sv.ExitCode != 0) {
				stopped = &services[i]
			}
		}
	}
	if stopped != nil {
		logs, _ := devstate.Docker(ctx, f.Path, devstate.ReadTimeout, devstate.LogsArgs(partOf[stopped.Name], stopped.Name, 20)...)
		out["lastLine"] = lastLineView{Service: stopped.Name, Line: devstate.LastLine(logs), ExitCode: stopped.ExitCode, Since: stopped.Since}
	}
	writeJSON(w, http.StatusOK, out)
}

// mergeServices: the defined services (config, with their file) with their containers' state; containers of
// services the selection does not define come after.
func mergeServices(defined, ps []devstate.Service) []devstate.Service {
	out := make([]devstate.Service, 0, len(defined))
	byName := map[string]devstate.Service{}
	for _, c := range ps {
		byName[c.Name] = c
	}
	seen := map[string]bool{}
	for _, d := range defined {
		if c, ok := byName[d.Name]; ok {
			c.File, c.Profiles = d.File, d.Profiles
			if c.Ports == "" {
				c.Ports = d.Ports
			}
			if c.Image == "" {
				c.Image = d.Image
			}
			d = c
		}
		seen[d.Name] = true
		out = append(out, d)
	}
	for _, c := range ps {
		if !seen[c.Name] {
			out = append(out, c)
		}
	}
	return out
}

// folderProfiles: the folder's saved profiles.
func (s *Server) folderProfiles(f store.Folder) ([]store.ComposeProfile, error) {
	all, err := s.st.ListComposeProfiles(f.ProjectID)
	if err != nil {
		return nil, err
	}
	out := []store.ComposeProfile{}
	for _, c := range all {
		if c.FolderID == f.ID {
			out = append(out, c)
		}
	}
	return out, nil
}

// GET /api/projects/{id}/docker/{folder}/logs?service=&tail=: a service's last lines (the service must be one the
// folder's active selection defines).
func (s *Server) getDockerLogs(w http.ResponseWriter, r *http.Request) {
	_, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	tail := defaultLogLines
	if v := r.URL.Query().Get("tail"); v != "" {
		if tail, err = strconv.Atoi(v); err != nil || tail < 1 || tail > maxLogLines {
			fail(w, badRequest("tail must be 1-1000"))
			return
		}
	}
	ctx := r.Context()
	sel, _ := s.activeSelection(ctx, f, devstate.FindComposeFiles(f.Path))
	name := r.URL.Query().Get("service")
	if !devstate.ValidName(name) {
		fail(w, badRequest("unknown service"))
		return
	}
	// the compose project (main or a separate stack) whose files define the service (as the actions check it)
	var part *devstate.Selection
	for _, pt := range devstate.Parts(f.Path, sel) {
		if _, ok := devstate.ServiceFiles(f.Path, pt.Files)[name]; ok {
			part = &pt
			break
		}
	}
	if part == nil {
		fail(w, badRequest("unknown service"))
		return
	}
	logs, err := devstate.Docker(ctx, f.Path, devstate.ReadTimeout, devstate.LogsArgs(*part, name, tail)...)
	if err != nil && logs == "" {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"service": name, "lines": logs})
}

// devChanged drops the cached state of the folder's checkout (in every project on it) and tells those projects'
// pages to refresh the bar (SSE devstate).
func (s *Server) devChanged(projectID, folderID int64) {
	p, err := s.st.GetProject(projectID)
	if err != nil {
		return
	}
	var key string
	for _, f := range p.Folders {
		if f.ID == folderID {
			key = devstate.Toplevel(f.Path)
		}
	}
	if key == "" {
		return
	}
	c := s.devc()
	c.mu.Lock()
	for path := range c.entries {
		if devstate.SameCheckout(path, key) {
			delete(c.entries, path)
		}
	}
	c.mu.Unlock()
	projects, err := s.st.ListProjects()
	if err != nil {
		return
	}
	for _, q := range projects {
		for _, f := range q.Folders {
			if devstate.SameCheckout(f.Path, key) {
				s.hub.Publish(q.ID, "devstate", map[string]int64{"projectId": q.ID, "folderId": f.ID})
				break
			}
		}
	}
}

// GET /api/projects/{id}/git/{folder}/diff?path=: the uncommitted diff of one changed file (path as the Git panel
// lists it, relative to the repo). Only a path that is among the changed files is read.
func (s *Server) getGitDiff(w http.ResponseWriter, r *http.Request) {
	_, f, err := s.devFolder(r)
	if err != nil {
		fail(w, err)
		return
	}
	ctx := r.Context()
	path := r.URL.Query().Get("path")
	files, _, err := devstate.Changes(ctx, f.Path)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if path == "" || !slices.ContainsFunc(files, func(c devstate.FileChange) bool { return c.Path == path }) {
		fail(w, badRequest("not a changed file"))
		return
	}
	d, err := devstate.FileDiff(ctx, f.Path, path)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}
