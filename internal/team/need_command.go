package team

import (
	"errors"
	"fmt"
	"strings"

	"hobstack/internal/mcp"
	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// maxNeedReason: the agent's reason on a need_command card.
const maxNeedReason = 500

// NeedCommand (MCP need_command): the agent's task cannot go on without a command that a Block rule covers. It opens
// a card in Needs you and on the task (access request kind blocked, the Block rule's prefix); the task waits on it like
// on any open access request (not stuck, not to review without report_done, not requeued). The user allows the
// prefix on the task (AllowCommandForTask: an unblock grant), in the project (AllowCommandInProject) or keeps it
// blocked (KeepBlocked); each wakes the agent.
func (t *Team) NeedCommand(c mcp.Caller, command, why string) (string, error) {
	command, why = strings.TrimSpace(command), strings.TrimSpace(why)
	var problems []string
	if c.TaskID == 0 {
		return "", errors.New("need_command works only while you work on a task")
	}
	if command == "" {
		problems = append(problems, "command: the exact command you need to run")
	}
	if why == "" {
		problems = append(problems, "why: why the task cannot be finished without it")
	}
	if len(problems) > 0 {
		return "", errors.New(strings.Join(problems, "; "))
	}
	why = clipTo(why, maxNeedReason)
	t.work.Lock()
	defer t.work.Unlock()
	task, err := t.st.GetTask(c.TaskID)
	if err != nil {
		return "", err
	}
	a, err := t.st.GetAgent(c.AgentID)
	if err != nil {
		return "", err
	}
	rules, err := t.EffectiveCommandRules(c.ProjectID)
	if err != nil {
		return "", err
	}
	mode, prefix := prompt.DenyingRule(command, rules)
	if mode != store.CmdBlock {
		return "This command is not blocked in this project: run it. If it is refused on an Ask rule, the user gets an approval card by itself.", nil
	}
	if granted, err := t.st.UnblockGrants(a.ID, task.ID); err == nil && contains(granted, prefix) {
		return fmt.Sprintf("The user already allowed %q on %s: run it.", prefix, task.Ref()), nil
	}
	openBefore, _ := t.st.CountOpenAccessRequests(c.ProjectID)
	if err := t.st.RecordBlockedNeed(c.ProjectID, a.ID, task.ID, clipTo(command, 1000), prefix, why); err != nil {
		return "", err
	}
	t.taskEvent(task, "needs_command", a.Name, fmt.Sprintf("%s cannot go on without %q, blocked in this project: %s", a.Name, prefix, why))
	if n, err := t.st.CountOpenAccessRequests(c.ProjectID); err == nil && n > openBefore && t.hooks != nil {
		t.hookEvent(task, store.HookNeedsYou)
	}
	t.emit(c.ProjectID, "access", map[string]any{"agentId": a.ID})
	return fmt.Sprintf("Sent to the user: %s waits until they allow %q or keep it blocked. End your run now without report_done; "+
		"you will get a note with their decision.", task.Ref(), prefix), nil
}

// KeepBlocked closes a need_command card without lifting the Block and tells the agent to go on without the command.
func (t *Team) KeepBlocked(accessID int64) error {
	t.work.Lock()
	r, err := t.st.GetAccessRequest(accessID)
	if err != nil {
		t.work.Unlock()
		return store.ErrNotFound
	}
	if r.Kind != store.AccessBlocked {
		t.work.Unlock()
		return ErrNotCommandRequest
	}
	if r.Dismissed {
		t.work.Unlock()
		return ErrRequestClosed
	}
	if err := t.st.DismissAccessRequest(r.ID); err != nil {
		t.work.Unlock()
		return err
	}
	msg := fmt.Sprintf("The user keeps %q blocked in this project. Finish the task without it if you can; otherwise call "+
		"report_done and say in not_done what is left because of it.", r.Prefix)
	if waiting, err := t.st.HasOpenAccessRequest(r.AgentID, derefID(r.TaskID)); err == nil && !waiting {
		if err := t.wakeAgent(r, msg); err != nil {
			t.work.Unlock()
			return err
		}
	}
	t.emit(r.ProjectID, "access", map[string]int64{"agentId": r.AgentID})
	t.work.Unlock()
	t.Kick(r.ProjectID)
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func clipTo(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
