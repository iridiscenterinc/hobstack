//go:build !windows

package hooks

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestDefaultExecKillsGroup: Kill ends the shell and the command it started in the background.
func TestDefaultExecKillsGroup(t *testing.T) {
	r, w := io.Pipe()
	p, err := DefaultExec().Start(t.TempDir(), os.Environ(), "sleep 60 & echo $!; sleep 60", w)
	if err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("child pid %q: %v", line, err)
	}
	go io.Copy(io.Discard, r) // keep the pipe drained after the first line
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { code, _ := p.Wait(); w.Close(); done <- code }()
	select {
	case code := <-done:
		if code == 0 {
			t.Fatalf("exit after kill: %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return after Kill")
	}
	// The killed child is reaped by init shortly after; a real process needs a bounded retry.
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(child, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("background child %d still alive: %v", child, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestWrapperStaysInCallersGroup: the command of a Claude Code hook runs in the wrapper's own
// process group (claude's), so killing claude's group ends it too. B commands get their own group.
func TestWrapperStaysInCallersGroup(t *testing.T) {
	var out, errb strings.Builder
	code := runCommand("ps -o pgid= -p $$", strings.NewReader(""), &out, &errb, os.Environ())
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	got, err := strconv.Atoi(strings.TrimSpace(out.String()))
	if err != nil {
		t.Fatalf("pgid %q: %v", out.String(), err)
	}
	if want := syscall.Getpgrp(); got != want {
		t.Fatalf("the hook command is in group %d, want the caller's %d", got, want)
	}
	cmd := shellCommand("true")
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setpgid {
		t.Fatal("group B commands must keep their own process group")
	}
}

func TestDefaultExecExitCodeAndOutput(t *testing.T) {
	var out strings.Builder
	p, err := DefaultExec().Start(t.TempDir(), append(os.Environ(), "HOBSTACK_X=yes"), "echo $HOBSTACK_X; exit 3", &out)
	if err != nil {
		t.Fatal(err)
	}
	code, err := p.Wait()
	if err != nil || code != 3 {
		t.Fatalf("wait: %d %v", code, err)
	}
	if out.String() != "yes\n" {
		t.Fatalf("output: %q", out.String())
	}
}
