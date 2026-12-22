//go:build windows

package devstate

import "os/exec"

// ownGroup: on Windows only the command itself is killed; WaitDelay (bounded) stops the wait on its pipes.
func ownGroup(cmd *exec.Cmd) {}
