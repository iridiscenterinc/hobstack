package main

import (
	"fmt"
	"os"

	"hobstack/internal/hooks"
)

// hookRun is `hobstack hook-run <rule file>`: the command claude runs for a project's Claude Code
// hook. It reads claude's JSON on stdin, runs the rule and exits with the code claude should see.
// It starts nothing else: no server, no data folder, no console setup.
func hookRun(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: hobstack hook-run <rule file>")
		return 1
	}
	return hooks.RunWrapper(args[0], os.Stdin, os.Stdout, os.Stderr, os.Environ())
}
