package team

import (
	"errors"
	"fmt"
	"strings"

	"hobstack/internal/mcp"
	"hobstack/internal/store"
)

// Hook requests: an agent's command hook waits in Needs you until the user approves it (like install_mcp: a command
// runs on their machine, with no command rules). Even Full autonomy does not skip it.

// needsApproval: the write leaves an enabled command rule that the user has not approved yet. old = the stored rule
// (nil = a new one). A new trigger or new text counts; a rename, a disabled rule, an instruction or a delete does not.
func needsApproval(old *store.Hook, h store.Hook) bool {
	if !h.Enabled || h.Action != store.HookActionCommand {
		return false
	}
	if old == nil || !old.Enabled || old.Action != store.HookActionCommand {
		return true
	}
	return old.Text != h.Text || old.Event != h.Event || old.Matcher != h.Matcher ||
		old.FromCol != h.FromCol || old.ToCol != h.ToCol || old.Column != h.Column
}

// requestHook saves the proposed rule as a request and tells the agent (no error).
func (t *Team) requestHook(c mcp.Caller, h store.Hook, stages []store.Stage) (string, error) {
	t.work.Lock()
	defer t.work.Unlock()
	r := store.HookRequest{ProjectID: c.ProjectID, AgentID: c.AgentID, Hook: h}
	if err := t.st.AddHookRequest(&r); err != nil {
		return "", err
	}
	t.emit(c.ProjectID, "hook_request", r)
	agents, _ := t.st.ListAgents(c.ProjectID)
	if h.ID == 0 {
		h.CreatedBy = &c.AgentID // the author shown for a new rule is the agent that asks
	}
	return "Sent to the user for approval in Needs you: " + hookDescription(h, stages, agents) +
		"\nIt is not active until they approve; tell the user.", nil
}

// HookRequestError: the user's approval cannot be applied (web: 400, or 409 when Conflict).
type HookRequestError struct {
	Msg      string
	Conflict bool
}

func (e *HookRequestError) Error() string { return e.Msg }

// ApproveHookRequest creates or changes the rule (checked again against the current stages and the limit), then tells the agent.
func (t *Team) ApproveHookRequest(id int64) (store.Hook, error) {
	t.work.Lock()
	r, err := t.st.GetHookRequest(id)
	if err != nil {
		t.work.Unlock()
		return store.Hook{}, err
	}
	if r.Status != store.HookRequestOpen {
		t.work.Unlock()
		return store.Hook{}, store.ErrConflict
	}
	h := r.Hook
	stages, err := t.st.ListStages(r.ProjectID)
	if err == nil {
		if cerr := store.CheckHook(h, stages); cerr != nil {
			err = &HookRequestError{Msg: "this rule is no longer valid: " + cerr.Error()}
		}
	}
	if err == nil && h.ID != 0 {
		var cur store.Hook
		if cur, err = t.st.GetHook(h.ID); errors.Is(err, store.ErrNotFound) {
			err = &HookRequestError{Msg: "the hook this request changes was deleted meanwhile; decline the request", Conflict: true}
		} else if err == nil {
			cur.Name, cur.Event, cur.Matcher, cur.FromCol, cur.ToCol, cur.Column = h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column
			cur.Action, cur.Text, cur.Enabled = h.Action, h.Text, h.Enabled
			if err = t.st.UpdateHook(&cur); err == nil {
				h = cur
			}
		}
	} else if err == nil {
		by := r.AgentID
		h.CreatedBy = &by
		if err = t.st.CreateHook(&h); errors.Is(err, store.ErrHooksFull) {
			err = &HookRequestError{Msg: err.Error()}
		}
	}
	if err != nil {
		t.work.Unlock()
		return store.Hook{}, err
	}
	if err := t.st.CloseHookRequest(id, store.HookRequestApproved); err != nil {
		t.work.Unlock()
		return store.Hook{}, err
	}
	t.note(r.ProjectID, r.AgentID, fmt.Sprintf("The user approved your hook %q: it is active now.", h.Name), false)
	r.Status = store.HookRequestApproved
	t.emit(r.ProjectID, "hook_request", r)
	t.emit(r.ProjectID, "hooks", map[string]int64{"projectId": r.ProjectID})
	t.work.Unlock()
	t.Kick(r.ProjectID)
	return h, nil
}

// DeclineHookRequest: the user declined; the agent learns and continues without the hook.
func (t *Team) DeclineHookRequest(id int64) error {
	t.work.Lock()
	r, err := t.st.GetHookRequest(id)
	if err == nil {
		err = t.st.CloseHookRequest(id, store.HookRequestDeclined)
	}
	if err != nil {
		t.work.Unlock()
		return err
	}
	t.note(r.ProjectID, r.AgentID, fmt.Sprintf("The user declined your hook %q. Continue without it.", strings.TrimSpace(r.Hook.Name)), false)
	r.Status = store.HookRequestDeclined
	t.emit(r.ProjectID, "hook_request", r)
	t.work.Unlock()
	t.Kick(r.ProjectID)
	return nil
}
