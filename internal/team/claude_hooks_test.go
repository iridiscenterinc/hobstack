package team

import (
	"slices"
	"strings"
	"testing"

	"hobstack/internal/store"
)

// TestRunEnvKeepsAccount: the HOBSTACK_* variables travel in Spec.HookEnv, never in Spec.Env, because
// a non-empty Env makes the runner drop the inherited account variables (a Default run must keep them).
func TestRunEnvKeepsAccount(t *testing.T) {
	f := setup(t)
	f.tm.SetFilesRoot(t.TempDir())
	f.tm.SetHookExe("/opt/hobstack")
	h := store.Hook{ProjectID: f.p.ID, Name: "fmt", Event: store.HookPostToolUse, Matcher: "Write", Action: store.HookActionCommand, Text: "echo hi", Enabled: true}
	if err := f.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	task := f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	spec := f.fs.last(t, f.rook)
	if spec.Env != nil {
		t.Fatalf("Default account: Env = %v", spec.Env)
	}
	for _, want := range []string{"HOBSTACK_PROJECT=" + itoa(f.p.ID), "HOBSTACK_PROJECT_NAME=ApiUnit", "HOBSTACK_AGENT=Rook",
		"HOBSTACK_TASK=T-" + itoa(int64(task.Number)), "HOBSTACK_TASK_ID=" + itoa(task.ID)} {
		if !slices.Contains(spec.HookEnv, want) {
			t.Errorf("HookEnv lacks %q: %v", want, spec.HookEnv)
		}
	}
	settings := argValue(spec.Args, "--settings")
	if !strings.Contains(settings, `"PostToolUse"`) || !strings.Contains(settings, "hook-run") || !strings.Contains(settings, "/opt/hobstack") {
		t.Fatalf("settings = %s", settings)
	}
}

// Without the exe or the files root (tests, odd setups) no hooks are written or passed.
func TestNoClaudeHooksWithoutRoot(t *testing.T) {
	f := setup(t)
	h := store.Hook{ProjectID: f.p.ID, Name: "fmt", Event: store.HookStop, Action: store.HookActionInstruction, Text: "tests", Enabled: true}
	if err := f.st.CreateHook(&h); err != nil {
		t.Fatal(err)
	}
	f.task(t, "A", f.rook, store.StatusQueued)
	mustReconcile(t, f)
	spec := f.fs.last(t, f.rook)
	if strings.Contains(argValue(spec.Args, "--settings"), `"hooks"`) || len(spec.HookEnv) != 0 {
		t.Fatalf("hooks without a root: %v %v", argValue(spec.Args, "--settings"), spec.HookEnv)
	}
}
