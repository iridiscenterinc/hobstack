package team

import (
	"log"
	"strconv"

	"hobstack/internal/config"
	"hobstack/internal/hooks"
	"hobstack/internal/prompt"
	"hobstack/internal/store"
)

// claudeHooks returns the project's Claude Code hooks for a run (group A rules) and the environment
// the wrapper sees: HOBSTACK_PROJECT, _PROJECT_NAME, _AGENT and, on a task, _TASK and _TASK_ID.
// The variables go in Spec.HookEnv, not Spec.Env: a non-empty Env makes the runner drop the
// inherited account variables. Nothing without the files root or the binary path (tests).
// A failure is logged and the run goes on without hooks.
func (t *Team) claudeHooks(p store.Project, a store.Agent, taskID int64) ([]prompt.HookCmd, []string) {
	if t.filesRoot == "" || t.hookExe == "" {
		return nil, nil
	}
	rules, err := t.st.ListHooks(p.ID)
	if err != nil {
		log.Printf("project %d: hooks: %v", p.ID, err)
		return nil, nil
	}
	cmds, err := hooks.ClaudeHooks(config.ProjectHooksDir(t.filesRoot, p.ID), t.hookExe, rules)
	if err != nil {
		log.Printf("project %d: hook files: %v", p.ID, err)
		return nil, nil
	}
	if len(cmds) == 0 {
		return nil, nil
	}
	env := []string{
		"HOBSTACK_PROJECT=" + strconv.FormatInt(p.ID, 10),
		"HOBSTACK_PROJECT_NAME=" + p.Name,
		"HOBSTACK_AGENT=" + a.Name,
		"HOBSTACK_AGENT_ID=" + strconv.FormatInt(a.ID, 10),
		"HOBSTACK_HOOK_REPORT=" + t.HookReportURL(), // the wrapper reports running commands here (hooks/report.go)
	}
	if taskID != 0 {
		if task, err := t.st.GetTask(taskID); err == nil {
			env = append(env, "HOBSTACK_TASK="+task.Ref(), "HOBSTACK_TASK_ID="+strconv.FormatInt(task.ID, 10))
		}
	}
	return cmds, env
}
