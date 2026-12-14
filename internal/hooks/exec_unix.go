//go:build !windows

package hooks

import (
	"os/exec"
	"syscall"
)

// shellCommand: sh -c, in a new process group (like the runner starts claude), so Kill reaches
// every process the command started. For HobStack's own hooks (group B).
func shellCommand(command string) *exec.Cmd {
	cmd := exec.Command("sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// wrapperCommand: sh -c in the caller's process group, for `hobstack hook-run` (Claude Code hooks).
// The wrapper runs inside claude's process group, so when the runner kills that group (Stop, the
// end after the result) the user's command dies with it instead of being reparented to init.
func wrapperCommand(command string) *exec.Cmd {
	return exec.Command("sh", "-c", command)
}

// killTree sends SIGKILL to the command's whole process group (the minus sign = the group).
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if err == syscall.ESRCH { // already gone
		return nil
	}
	return err
}
