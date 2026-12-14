package hooks

import (
	"errors"
	"io"
	"os/exec"
	"time"
)

// Execer starts a hook command. The real one is DefaultExec; tests use a fake.
type Execer interface {
	// Start runs command through the shell in dir with env (the full environment), writing
	// stdout and stderr to out. out must be safe for use from several goroutines.
	Start(dir string, env []string, command string, out io.Writer) (Proc, error)
}

// Proc is a started command.
type Proc interface {
	// Wait blocks until the command ends and returns its exit code (-1 when it was killed by a
	// signal). err is only for failures other than a non-zero exit.
	Wait() (exit int, err error)
	// Kill ends the command and everything it started (its whole process group / tree).
	Kill() error
}

// pipeGrace: after the shell exits, how long Wait still waits for a background child that keeps
// the output pipe open (a dev server started with &). Then the pipe is closed and the hook ends.
const pipeGrace = 5 * time.Second

// DefaultExec runs commands with sh -c (cmd /C on Windows), each in its own process group.
func DefaultExec() Execer { return osExec{} }

type osExec struct{}

func (osExec) Start(dir string, env []string, command string, out io.Writer) (Proc, error) {
	cmd := shellCommand(command) // exec_unix.go / exec_windows.go
	cmd.Dir = dir
	cmd.Env = env
	// The same writer for both: exec then uses one pipe, so the order of stdout / stderr lines is kept.
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.WaitDelay = pipeGrace
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &osProc{cmd: cmd}, nil
}

type osProc struct{ cmd *exec.Cmd }

func (p *osProc) Wait() (int, error) {
	err := p.cmd.Wait()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exitErr):
		return exitErr.ExitCode(), nil
	case errors.Is(err, exec.ErrWaitDelay) && p.cmd.ProcessState != nil:
		// the shell ended, but a background child kept the output open: the shell's code counts
		return p.cmd.ProcessState.ExitCode(), nil
	}
	return -1, err
}

func (p *osProc) Kill() error { return killTree(p.cmd) }
