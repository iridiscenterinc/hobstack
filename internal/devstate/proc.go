package devstate

import (
	"os"
	"os/exec"
	"strings"
	"time"
)

// pipeGrace: after the timeout kills the command, how long Wait waits for a child that still holds its output
// (an ssh behind git, the compose plugin behind docker) before giving up on the pipes.
const pipeGrace = 3 * time.Second

// bounded makes the timeout hold: the command runs in its own process group (Unix), the whole group is killed when
// the context ends, and Wait stops waiting for the output pipes pipeGrace later.
func bounded(cmd *exec.Cmd) {
	cmd.WaitDelay = pipeGrace
	ownGroup(cmd) // proc_unix.go / proc_windows.go
}

// gitEnv: the environment of every git command. ssh in batch mode (unless the user set their own ssh command), so
// a passphrase or host-key prompt fails at once instead of waiting on a terminal nobody sees.
func gitEnv(extra ...string) []string {
	env := append(os.Environ(), extra...)
	env = append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" {
		env = append(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes")
	}
	return env
}

// dockerEnv: the environment without COMPOSE_FILE / COMPOSE_PROFILES, so the -f / --profile given are all that counts.
func dockerEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "COMPOSE_FILE=") && !strings.HasPrefix(kv, "COMPOSE_PROFILES=") {
			env = append(env, kv)
		}
	}
	return env
}
