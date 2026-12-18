package web

import (
	"errors"
	"net/http"

	"hobstack/internal/hooks"
	"hobstack/internal/store"
)

// The project hooks API (rules, the runs of a task, stop a run).
// Spec: docs/superpowers/specs/2026-12-14-hobstack-project-hooks-design.md

// SetHooks enables the hook runs on tasks and Stop (nil = no hooks, as in tests).
func (s *Server) SetHooks(m *hooks.Manager) { s.hooks = m }

// hookInput is the body of a rule (create and update).
type hookInput struct {
	Name    string `json:"name"`
	Event   string `json:"event"`
	Matcher string `json:"matcher"`
	From    string `json:"from"`
	To      string `json:"to"`
	Column  string `json:"column"`
	Action  string `json:"action"`
	Text    string `json:"text"`
	Enabled *bool  `json:"enabled"` // omitted = on
}

// apply copies the input into the rule and validates it against the project's stages.
func (in hookInput) apply(st *store.Store, h *store.Hook) error {
	h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column = in.Name, in.Event, in.Matcher, in.From, in.To, in.Column
	h.Action, h.Text = in.Action, in.Text
	if in.Enabled != nil {
		h.Enabled = *in.Enabled
	} else if h.ID == 0 {
		h.Enabled = true
	}
	stages, err := st.ListStages(h.ProjectID)
	if err != nil {
		return err
	}
	if err := store.CheckHook(*h, stages); err != nil {
		return badRequest(err.Error())
	}
	return nil
}

// hooksChanged tells the open pages of the project to reload the rules.
func (s *Server) hooksChanged(projectID int64) {
	s.hub.Publish(projectID, "hooks", map[string]int64{"projectId": projectID})
}

// hookFail: the "too many rules" error is a 400, the rest goes through fail.
func hookFail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrHooksFull) {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	fail(w, err)
}

// GET /api/projects/{id}/hooks
func (s *Server) listHooks(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	list, err := s.st.ListHooks(pid)
	if err != nil {
		fail(w, err)
		return
	}
	if list == nil {
		list = []store.Hook{}
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/projects/{id}/hooks
func (s *Server) createHook(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	var in hookInput
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	h := store.Hook{ProjectID: pid}
	if err := in.apply(s.st, &h); err != nil {
		fail(w, err)
		return
	}
	if err := s.st.CreateHook(&h); err != nil {
		hookFail(w, err)
		return
	}
	s.hooksChanged(pid)
	writeJSON(w, http.StatusCreated, h)
}

// PUT /api/hooks/{id}
func (s *Server) updateHook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	h, err := s.st.GetHook(id)
	if err != nil {
		fail(w, err)
		return
	}
	var in hookInput
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	if err := in.apply(s.st, &h); err != nil {
		fail(w, err)
		return
	}
	if err := s.st.UpdateHook(&h); err != nil {
		fail(w, err)
		return
	}
	s.hooksChanged(h.ProjectID)
	writeJSON(w, http.StatusOK, h)
}

// DELETE /api/hooks/{id}
func (s *Server) deleteHook(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	h, err := s.st.GetHook(id)
	if err != nil {
		fail(w, err)
		return
	}
	if err := s.st.DeleteHook(id); err != nil {
		fail(w, err)
		return
	}
	s.hooksChanged(h.ProjectID)
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/projects/{id}/hooks/order {ids}: the new order; ids must be exactly the project's rules.
func (s *Server) reorderHooks(w http.ResponseWriter, r *http.Request) {
	pid, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetProject(pid); err != nil {
		fail(w, err)
		return
	}
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	list, err := s.st.ListHooks(pid)
	if err != nil {
		fail(w, err)
		return
	}
	// exactly the project's rules, each once
	have := map[int64]bool{}
	for _, h := range list {
		have[h.ID] = true
	}
	if len(in.IDs) != len(list) {
		writeErr(w, http.StatusBadRequest, "the order must list every hook of the project")
		return
	}
	for _, id := range in.IDs {
		if !have[id] {
			writeErr(w, http.StatusBadRequest, "the order must list every hook of the project, once each")
			return
		}
		delete(have, id)
	}
	if err := s.st.ReorderHooks(pid, in.IDs); err != nil {
		fail(w, err)
		return
	}
	s.hooksChanged(pid)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/tasks/{id}/hooks: the task's runs, newest first, with their output.
func (s *Server) taskHookRuns(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if _, err := s.st.GetTask(id); err != nil {
		fail(w, err)
		return
	}
	runs, err := s.st.ListHookRuns(id)
	if err != nil {
		fail(w, err)
		return
	}
	// the command of each run's rule as it is now (hook_runs keep no copy of it): "" when the rule
	// was deleted; a rule edited since then shows its new text
	commands := map[int64]string{}
	if len(runs) > 0 {
		rules, err := s.st.ListHooks(runs[0].ProjectID)
		if err != nil {
			fail(w, err)
			return
		}
		for _, h := range rules {
			if h.Action == store.HookActionCommand {
				commands[h.ID] = h.Text
			}
		}
	}
	out := make([]hookRunView, 0, len(runs))
	for _, run := range runs {
		// a running run's output is not in the store until it ends: the live tail comes from the manager
		if s.hooks != nil && run.Status == store.HookStatusRunning {
			if live, ok := s.hooks.LiveOutput(run.ID); ok {
				run.Output = live
			}
		}
		out = append(out, hookRunView{HookRun: run, Command: commands[run.HookID]})
	}
	writeJSON(w, http.StatusOK, out)
}

// hookRunView is a run in GET /api/tasks/{id}/hooks: the row plus its rule's current command.
type hookRunView struct {
	store.HookRun
	Command string `json:"command"`
}

// POST /api/hook-runs/{id}/stop: ends a running or waiting command.
func (s *Server) stopHookRun(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		fail(w, err)
		return
	}
	if s.hooks == nil {
		writeErr(w, http.StatusServiceUnavailable, "hooks are not available")
		return
	}
	if err := s.hooks.Stop(id); err != nil {
		fail(w, err) // unknown or finished run: ErrNotFound = 404
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// hookView is the "hook" field of a task: what its hooks do right now.
type hookView struct {
	HeldColumn string       `json:"heldColumn"` // the column the board draws the task in; "" = not held
	Running    *hookRunning `json:"running"`
	Waiting    []string     `json:"waiting"`
}

type hookRunning struct {
	RunID int64  `json:"runId"`
	Name  string `json:"name"`
}

// hookOf returns the task's hook view; nil when it has no held column, no running and no waiting command.
func (s *Server) hookOf(taskID int64) *hookView {
	if s.hooks == nil {
		return nil
	}
	v := s.hooks.View(taskID)
	if v.HeldColumn == "" && v.Running == nil && len(v.Waiting) == 0 {
		return nil
	}
	out := &hookView{HeldColumn: v.HeldColumn, Waiting: v.Waiting}
	if out.Waiting == nil {
		out.Waiting = []string{}
	}
	if v.Running != nil {
		out.Running = &hookRunning{RunID: v.Running.ID, Name: v.Running.HookName}
	}
	return out
}

// hookReportStart / hookReportEnd: the live report of `hobstack hook-run` while a project's Claude Code hook command
// runs in an agent's run (team/claude_hooks_live.go). The secret in the path is this process's (a run started by an
// older process reports nowhere). The wrapper waits at most 300 ms for these answers.
func (s *Server) hookReportStart(w http.ResponseWriter, r *http.Request) {
	if !s.team.HookReportSecretOK(r.PathValue("secret")) {
		fail(w, store.ErrNotFound)
		return
	}
	var in hooks.ReportStart
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	key, err := s.team.HookStarted(in)
	if err != nil {
		fail(w, badRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"key": key})
}

func (s *Server) hookReportEnd(w http.ResponseWriter, r *http.Request) {
	if !s.team.HookReportSecretOK(r.PathValue("secret")) {
		fail(w, store.ErrNotFound)
		return
	}
	var in hooks.ReportEnd
	if err := decode(r, &in); err != nil {
		fail(w, err)
		return
	}
	s.team.HookEnded(in)
	w.WriteHeader(http.StatusNoContent)
}
