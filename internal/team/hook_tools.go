package team

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// The MCP tools for project hooks (list/create/update/delete_hook), for every agent of the project.
// list works in any run; changes only in a run started from a user message in chat (like create_recurring),
// even with Full autonomy. The same rules and validation as the Hooks tab (store.CheckHook).
// Like the web hooks API, the tools do not take t.work (a rule is one row); only a hook request, which also leaves
// a note, takes it for a moment.
//
// An agent can never make a command run that the user has not approved: a write that would leave an ENABLED command
// rule with a new command (or a new trigger) becomes a hook request in Needs you (hook_requests.go).

// hookAgentCheck: the caller must still exist; write also requires the user's message in chat.
func (t *Team) hookAgentCheck(c mcp.Caller, write bool) error {
	agents, err := t.st.ListAgents(c.ProjectID)
	if err != nil {
		return err
	}
	if _, ok := store.FindAgent(agents, c.AgentID); !ok {
		return errors.New("your agent no longer exists")
	}
	if write {
		if _, fromChat := t.requestOf(c.AgentID, c.RunID); !fromChat {
			return errNotAsked
		}
	}
	return nil
}

// columnKeyOf: the column given by the agent (a standard name, a stage name or a key) -> board column key.
// "" and "any" = any column ("").
func columnKeyOf(name string, stages []store.Stage) (string, error) {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return "", nil
	}
	// a stage named like a standard column ("Done", "any") wins: the exact stage name first
	for _, st := range stages {
		if strings.EqualFold(st.Name, strings.TrimSpace(name)) {
			return fmt.Sprintf("stage:%d", st.ID), nil
		}
	}
	if n == "any" {
		return "", nil
	}
	switch strings.NewReplacer("_", " ", "-", " ").Replace(n) {
	case "queued":
		return "queued", nil
	case "in progress":
		return "in_progress", nil
	case "review":
		return "review", nil
	case "done":
		return "done", nil
	}
	for _, st := range stages {
		if n == fmt.Sprintf("stage:%d", st.ID) {
			return fmt.Sprintf("stage:%d", st.ID), nil
		}
	}
	names := []string{"Queued", "In progress", "Review", "Done"}
	for _, st := range stages {
		names = append(names, st.Name)
	}
	return "", fmt.Errorf("%q is not a column of this project (columns: %s; a stage can also be given as stage:<id>)", name, strings.Join(names, ", "))
}

// columnText: a column key as a name for the agent ("any" when empty)
func columnText(key string, stages []store.Stage) string {
	if key == "" {
		return "any"
	}
	if l := store.ColumnLabel(key, stages); l != "" {
		return l
	}
	return key + " (deleted column)"
}

// hookOf: rule H-<id> (or just the id) from the caller's project; another project = nonexistent
func (t *Team) hookOf(projectID int64, ref string) (store.Hook, error) {
	s := strings.TrimSpace(ref)
	if len(s) > 2 && strings.EqualFold(s[:2], "H-") {
		s = s[2:]
	}
	notFound := fmt.Errorf("%q is not a hook of this project; use an id from list_hooks", ref)
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return store.Hook{}, notFound
	}
	h, err := t.st.GetHook(id)
	if errors.Is(err, store.ErrNotFound) || (err == nil && h.ProjectID != projectID) {
		return store.Hook{}, notFound
	}
	return h, err
}

// hookDescription: the whole rule, as in list_hooks and in the answers of the changes
func hookDescription(h store.Hook, stages []store.Stage, agents []store.Agent) string {
	var b strings.Builder
	if h.ID == 0 {
		fmt.Fprintf(&b, "new hook %q: event %s", h.Name, h.Event) // a request not saved yet
	} else {
		fmt.Fprintf(&b, "H-%d %q: event %s", h.ID, h.Name, h.Event)
	}
	if h.Matcher != "" {
		fmt.Fprintf(&b, ", matcher %q", h.Matcher)
	}
	switch h.Event {
	case store.HookBeforeMove:
		fmt.Fprintf(&b, ", from %s to %s", columnText(h.FromCol, stages), columnText(h.ToCol, stages))
	case store.HookEnteredColumn:
		fmt.Fprintf(&b, ", column %s", columnText(h.Column, stages))
	}
	state := "on"
	if !h.Enabled {
		state = "off"
	}
	fmt.Fprintf(&b, ", %s, %s, %s", h.Action, state, "created by "+hookAuthor(h, agents))
	fmt.Fprintf(&b, "\n  %s: %s", h.Action, h.Text)
	return b.String()
}

func hookAuthor(h store.Hook, agents []store.Agent) string {
	if h.CreatedBy == nil {
		return "the user"
	}
	if a, ok := store.FindAgent(agents, *h.CreatedBy); ok {
		return a.Name
	}
	return "an agent"
}

func (t *Team) hooksChanged(projectID int64) {
	t.emit(projectID, "hooks", map[string]int64{"projectId": projectID})
}

const hookReminder = " Tell the user exactly what this rule does (event, columns, and the full command or text)."

func (t *Team) ListHooksFor(c mcp.Caller) (string, error) {
	if err := t.hookAgentCheck(c, false); err != nil {
		return "", err
	}
	list, err := t.st.ListHooks(c.ProjectID)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "No hooks in this project.", nil
	}
	stages, err := t.st.ListStages(c.ProjectID)
	if err != nil {
		return "", err
	}
	agents, err := t.st.ListAgents(c.ProjectID)
	if err != nil {
		return "", err
	}
	lines := make([]string, len(list))
	for i, h := range list {
		lines[i] = hookDescription(h, stages, agents)
	}
	return strings.Join(lines, "\n"), nil
}

// hookApply: copies the fields given (nil = unchanged) onto h, maps the column names and validates the rule
func (t *Team) hookApply(h *store.Hook, in mcp.HookFields) ([]store.Stage, error) {
	stages, err := t.st.ListStages(h.ProjectID)
	if err != nil {
		return nil, err
	}
	if in.Name != nil {
		h.Name = strings.TrimSpace(*in.Name)
	}
	if in.Event != nil && strings.TrimSpace(*in.Event) != h.Event {
		h.Event = strings.TrimSpace(*in.Event)
		// a new event: drop the filters it does not use (the ones given in this call are applied below and checked)
		if h.Event != store.HookPreToolUse && h.Event != store.HookPostToolUse {
			h.Matcher = ""
		}
		if h.Event != store.HookBeforeMove {
			h.FromCol, h.ToCol = "", ""
		}
		if h.Event != store.HookEnteredColumn {
			h.Column = ""
		}
	}
	if in.Matcher != nil {
		h.Matcher = strings.TrimSpace(*in.Matcher)
	}
	if in.Action != nil {
		h.Action = strings.ToLower(strings.TrimSpace(*in.Action))
	}
	if in.Text != nil {
		h.Text = strings.TrimSpace(*in.Text)
	}
	if in.Enabled != nil {
		h.Enabled = *in.Enabled
	}
	for _, f := range []struct {
		in  *string
		dst *string
	}{{in.From, &h.FromCol}, {in.To, &h.ToCol}, {in.Column, &h.Column}} {
		if f.in == nil {
			continue
		}
		if *f.dst, err = columnKeyOf(*f.in, stages); err != nil {
			return nil, err
		}
	}
	if err := store.CheckHook(*h, stages); err != nil {
		return nil, err
	}
	return stages, nil
}

func (t *Team) CreateHookFor(c mcp.Caller, in mcp.HookFields) (string, error) {
	if err := t.hookAgentCheck(c, true); err != nil {
		return "", err
	}
	by := c.AgentID
	h := store.Hook{ProjectID: c.ProjectID, Enabled: true, CreatedBy: &by}
	stages, err := t.hookApply(&h, in)
	if err != nil {
		return "", err
	}
	if needsApproval(nil, h) {
		return t.requestHook(c, h, stages)
	}
	if err := t.st.CreateHook(&h); err != nil {
		return "", err // store.ErrHooksFull says why
	}
	t.hooksChanged(c.ProjectID)
	agents, _ := t.st.ListAgents(c.ProjectID)
	return "Created " + hookDescription(h, stages, agents) + "." + hookReminder, nil
}

func (t *Team) UpdateHookFor(c mcp.Caller, ref string, in mcp.HookFields) (string, error) {
	if err := t.hookAgentCheck(c, true); err != nil {
		return "", err
	}
	h, err := t.hookOf(c.ProjectID, ref)
	if err != nil {
		return "", err
	}
	if in.Empty() {
		return "", errors.New("nothing to change: pass at least one field besides id")
	}
	old := h
	stages, err := t.hookApply(&h, in)
	if err != nil {
		return "", err
	}
	if needsApproval(&old, h) {
		return t.requestHook(c, h, stages)
	}
	if err := t.st.UpdateHook(&h); err != nil {
		return "", err
	}
	t.hooksChanged(c.ProjectID)
	agents, _ := t.st.ListAgents(c.ProjectID)
	return "Updated " + hookDescription(h, stages, agents) + "." + hookReminder, nil
}

func (t *Team) DeleteHookFor(c mcp.Caller, ref string) (string, error) {
	if err := t.hookAgentCheck(c, true); err != nil {
		return "", err
	}
	h, err := t.hookOf(c.ProjectID, ref)
	if err != nil {
		return "", err
	}
	if err := t.st.DeleteHook(h.ID); err != nil {
		return "", err
	}
	t.hooksChanged(c.ProjectID)
	return fmt.Sprintf("Deleted H-%d %q (%s: %s). Tell the user.", h.ID, h.Name, h.Action, h.Text), nil
}
