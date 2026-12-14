//go:build !windows

package hooks

import (
	"os/exec"
	"syscall"
)

// shellCommand: sh -c, in a new process group (like the runner starts claude), so Kill reaches
// every process the command started.
func shellCommand(command string) *exec.Cmd {
	cmd := exec.Command("sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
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
