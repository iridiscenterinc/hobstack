package team

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"hobstack/internal/store"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@x", "GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@x",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestWorkingInSameRepo(t *testing.T) {
	f := setup(t)
	dir := f.p.Folders[0].Path
	f.task(t, "Write the importer", f.rook, store.StatusQueued)
	if err := f.tm.Reconcile(f.p.ID); err != nil || f.fs.count() != 1 {
		t.Fatalf("reconcile: %v, %d runs", err, f.fs.count())
	}
	if name, ok := f.tm.WorkingIn(dir); !ok || name != "Rook" {
		t.Fatalf("WorkingIn(folder) = %q %v", name, ok)
	}
	if name, ok := f.tm.WorkingIn(filepath.Dir(dir)); !ok || name != "Rook" {
		t.Fatalf("WorkingIn(parent) = %q %v", name, ok)
	}
	if _, ok := f.tm.WorkingIn(t.TempDir()); ok {
		t.Fatal("another folder counted as working")
	}
}

func TestHoldFolderRefusedWhileWorking(t *testing.T) {
	f := setup(t)
	f.task(t, "Write the importer", f.rook, store.StatusQueued)
	f.tm.Reconcile(f.p.ID)
	_, err := f.tm.HoldFolder(f.p.Folders[0].Path, nil)
	var busy FolderBusyError
	if !errors.As(err, &busy) || busy.Agent != "Rook" {
		t.Fatalf("err = %v", err)
	}
}

func TestHoldFolderExtraBusy(t *testing.T) {
	f := setup(t)
	_, err := f.tm.HoldFolder(f.p.Folders[0].Path, func() bool { return true })
	var busy FolderBusyError
	if !errors.As(err, &busy) {
		t.Fatalf("err = %v", err)
	}
	release, err := f.tm.HoldFolder(f.p.Folders[0].Path, func() bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	release()
	release() // twice is harmless
}

func TestHoldBlocksReconcile(t *testing.T) {
	f := setup(t)
	release, err := f.tm.HoldFolder(f.p.Folders[0].Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.task(t, "Write the importer", f.rook, store.StatusQueued)
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.fs.count(); n != 0 {
		t.Fatalf("held folder: %d runs started", n)
	}
	if p, _ := f.st.GetProject(f.p.ID); p.Paused {
		t.Fatal("a held folder paused the project")
	}
	release()
	if err := f.tm.Reconcile(f.p.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.fs.count(); n != 1 {
		t.Fatalf("after release: %d runs, want 1", n)
	}
}

func TestRunRecordsBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	f := setup(t)
	dir := f.p.Folders[0].Path
	gitRun(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x\n"), 0o644)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	gitRun(t, dir, "switch", "-q", "-c", "feat/x")
	f.task(t, "Write the importer", f.rook, store.StatusQueued)
	f.tm.Reconcile(f.p.ID)
	spec := f.fs.last(t, f.rook)
	r, err := f.st.GetRun(spec.ID)
	if err != nil || r.GitBranch != "feat/x" {
		t.Fatalf("run = %+v, %v", r, err)
	}
}

// A run being started (Reconcile under t.work, before the run enters t.active) must not let a hold slip in: HoldFolder
// waits for the start to finish, then sees the run and refuses.
func TestHoldWaitsForAStartInFlight(t *testing.T) {
	f := setup(t)
	f.tm.work.Lock() // a start in flight: Reconcile checked the holds and is still inside startRunOpts
	got := make(chan error, 1)
	go func() {
		release, err := f.tm.HoldFolder(f.p.Folders[0].Path, nil)
		if release != nil {
			release()
		}
		got <- err
	}()
	select {
	case err := <-got:
		f.tm.work.Unlock()
		t.Fatalf("HoldFolder returned (%v) while a run start was in flight", err)
	case <-time.After(200 * time.Millisecond):
	}
	f.tm.work.Unlock()
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}
