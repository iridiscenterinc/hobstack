//go:build windows

package hooks

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// shellCommand: cmd /S /C "<command>" with the command line passed as written (Go's argument
// quoting would change quotes inside the user's command; see windowsCmdLine). No window opens.
func shellCommand(command string) *exec.Cmd {
	shell := os.Getenv("ComSpec")
	if shell == "" {
		shell = "cmd.exe"
	}
	cmd := exec.Command(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: windowsCmdLine(command), HideWindow: true}
	return cmd
}

// wrapperCommand: the same as shellCommand on Windows (no process groups to stay in).
func wrapperCommand(command string) *exec.Cmd { return shellCommand(command) }

// killTree ends the command and its children with taskkill /T (Windows has no process groups
// the way unix does); if taskkill fails, at least the shell itself is killed.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if err := kill.Run(); err != nil {
		return cmd.Process.Kill()
	}
	return nil
}
