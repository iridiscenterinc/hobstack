package devstate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// run runs git in dir and fails the test on error.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Ana", "GIT_AUTHOR_EMAIL=a@x", "GIT_COMMITTER_NAME=Ana",
		"GIT_COMMITTER_EMAIL=a@x", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, rel, text, msg string) {
	t.Helper()
	write(t, dir, rel, text)
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", msg)
}

// newRepo: a repo on main with one commit, cloned from a bare origin (so origin/HEAD and the upstream exist).
func newRepo(t *testing.T) (dir, origin string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	seed := filepath.Join(root, "seed")
	os.MkdirAll(seed, 0o755)
	run(t, seed, "init", "-q", "-b", "main")
	commit(t, seed, "README.md", "hi\n", "init")
	origin = filepath.Join(root, "origin.git")
	run(t, root, "clone", "-q", "--bare", seed, origin)
	dir = filepath.Join(root, "work")
	run(t, root, "clone", "-q", origin, dir)
	return dir, origin
}

var ctx = context.Background()

func TestStateBasic(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "a.go", "package a\n", "local")
	s := ReadGit(ctx, dir)
	if !s.Repo || s.Branch != "main" || s.Detached || !s.HasUpstream || s.Upstream != "origin/main" || s.Ahead != 1 || s.Behind != 0 {
		t.Fatalf("state = %+v", s)
	}
	if s.Base != "main" || s.BaseAhead != 1 || s.BaseBehind != 0 {
		t.Fatalf("base: %+v (the base branch compares to its upstream)", s)
	}
	if s.Worktree != "main worktree" {
		t.Fatalf("worktree = %q", s.Worktree)
	}
}

func TestStateFeatureVsBase(t *testing.T) {
	dir, _ := newRepo(t)
	run(t, dir, "switch", "-q", "-c", "feat/a")
	commit(t, dir, "a.go", "1\n", "a1")
	commit(t, dir, "a.go", "2\n", "a2")
	s := ReadGit(ctx, dir)
	if s.Branch != "feat/a" || s.Base != "main" || s.BaseAhead != 2 || s.BaseBehind != 0 || s.HasUpstream {
		t.Fatalf("state = %+v", s)
	}
}

func TestStateBaseFromOriginHEAD(t *testing.T) {
	dir, _ := newRepo(t)
	run(t, dir, "switch", "-q", "-c", "develop")
	run(t, dir, "push", "-q", "-u", "origin", "develop")
	run(t, dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/develop")
	if s := ReadGit(ctx, dir); s.Base != "develop" {
		t.Fatalf("base = %q", s.Base)
	}
}

func TestStateFallbackMaster(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "master")
	commit(t, dir, "a", "1\n", "init")
	run(t, dir, "switch", "-q", "-c", "x")
	if s := ReadGit(ctx, dir); s.Base != "master" {
		t.Fatalf("base = %q", s.Base)
	}
}

func TestStateNoUpstream(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	commit(t, dir, "a", "1\n", "init")
	s := ReadGit(ctx, dir)
	if !s.Repo || s.HasUpstream || s.Upstream != "" || s.Ahead != 0 {
		t.Fatalf("state = %+v", s)
	}
}

func TestStateDetached(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "a", "1\n", "two")
	run(t, dir, "checkout", "-q", "HEAD~1")
	s := ReadGit(ctx, dir)
	short := run(t, dir, "rev-parse", "--short", "HEAD")
	if !s.Detached || s.Branch != short {
		t.Fatalf("state = %+v, want detached at %s", s, short)
	}
}

func TestStateEmptyRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "new.txt", "x\n")
	s := ReadGit(ctx, dir)
	if !s.Repo || s.Branch != "main" || s.Changed != 1 {
		t.Fatalf("state = %+v", s)
	}
	files, total, err := Changes(ctx, dir)
	if err != nil || total != 1 || files[0].Letter != "?" {
		t.Fatalf("changes = %+v %d %v", files, total, err)
	}
}

func TestStateSubfolder(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "backend/main.go", "package main\n", "backend")
	sub := filepath.Join(dir, "backend")
	s := ReadGit(ctx, sub)
	real, _ := filepath.EvalSymlinks(dir)
	got, _ := filepath.EvalSymlinks(s.Toplevel)
	if !s.Repo || got != real {
		t.Fatalf("toplevel = %q, want %q", s.Toplevel, real)
	}
	if tl, _ := filepath.EvalSymlinks(Toplevel(sub)); tl != real {
		t.Fatalf("Toplevel = %q", tl)
	}
}

func TestStateNotRepo(t *testing.T) {
	dir := t.TempDir()
	s := ReadGit(ctx, dir)
	if s.Repo || s.Err != "" {
		t.Fatalf("state = %+v", s)
	}
	if Toplevel(dir+"/") != filepath.Clean(dir) {
		t.Fatalf("Toplevel = %q", Toplevel(dir))
	}
}

func TestBranchesOrderAndCounts(t *testing.T) {
	dir, _ := newRepo(t)
	run(t, dir, "switch", "-q", "-c", "feat/a")
	commit(t, dir, "a", "1\n", "a1")
	commit(t, dir, "a", "2\n", "a2")
	run(t, dir, "switch", "-q", "main")
	commit(t, dir, "m", "1\n", "m1")
	bs, err := Branches(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(bs) != 2 || bs[0].Name != "main" || !bs[0].Current || !bs[0].VsUpstream || bs[0].Ahead != 1 {
		t.Fatalf("branches = %+v", bs)
	}
	if bs[1].Name != "feat/a" || bs[1].Ahead != 2 || bs[1].Behind != 1 || bs[1].Author != "Ana" || bs[1].When.IsZero() {
		t.Fatalf("feat/a = %+v", bs[1])
	}
}

func TestChangesLettersAndNumstat(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "m.go", "a\nb\nc\n", "base")
	commit(t, dir, "gone.go", "x\n", "gone")
	commit(t, dir, "old.go", "same\n", "old")
	write(t, dir, "m.go", "a\nB\nc\nd\ne\n")
	os.Remove(filepath.Join(dir, "gone.go"))
	run(t, dir, "mv", "old.go", "new.go")
	write(t, dir, "fresh.txt", "1\n")
	files, total, err := Changes(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileChange{}
	for _, f := range files {
		got[f.Path] = f
	}
	if total != 4 || len(files) != 4 {
		t.Fatalf("files = %+v", files)
	}
	if m := got["m.go"]; m.Letter != "M" || m.Added != 3 || m.Deleted != 1 {
		t.Errorf("m.go = %+v", m)
	}
	if got["gone.go"].Letter != "D" || got["new.go"].Letter != "R" || got["fresh.txt"].Letter != "?" {
		t.Errorf("letters = %+v", got)
	}
	s := ReadGit(ctx, dir)
	if s.Changed != 4 || s.Added < 3 || s.Deleted < 2 {
		t.Errorf("summary = %+v", s)
	}
}

func TestChangesCap(t *testing.T) {
	dir, _ := newRepo(t)
	for i := 0; i < 250; i++ {
		write(t, dir, fmt.Sprintf("f%03d.txt", i), "x\n")
	}
	files, total, err := Changes(ctx, dir)
	if err != nil || len(files) != 200 || total != 250 {
		t.Fatalf("len %d total %d err %v", len(files), total, err)
	}
}

func TestWorktreeLabel(t *testing.T) {
	dir, _ := newRepo(t)
	wt := filepath.Join(filepath.Dir(dir), "wt")
	run(t, dir, "worktree", "add", "-q", "-b", "side", wt)
	s := ReadGit(ctx, wt)
	real, _ := filepath.EvalSymlinks(dir)
	if s.Worktree != "worktree of "+real && s.Worktree != "worktree of "+dir {
		t.Fatalf("worktree = %q", s.Worktree)
	}
}

func TestChangesRelToSubfolder(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "backend/a.go", "1\n", "a")
	write(t, dir, "backend/a.go", "2\n")
	write(t, dir, "top.txt", "x\n")
	files, _, err := Changes(ctx, filepath.Join(dir, "backend"))
	if err != nil {
		t.Fatal(err)
	}
	rel := map[string]string{}
	for _, f := range files {
		rel[f.Path] = f.Rel
	}
	if rel["backend/a.go"] != "a.go" || rel["top.txt"] != "" {
		t.Fatalf("rel = %v", rel)
	}
}

func TestRemoteBranches(t *testing.T) {
	dir, origin := newRepo(t)
	// another clone pushes two branches; one has a local copy here after the fetch
	other := filepath.Join(filepath.Dir(origin), "other")
	run(t, filepath.Dir(origin), "clone", "-q", origin, other)
	run(t, other, "switch", "-q", "-c", "feat/remote")
	commit(t, other, "r.txt", "r\n", "r")
	run(t, other, "push", "-q", "origin", "feat/remote")
	run(t, other, "switch", "-q", "-c", "fix/both")
	run(t, other, "push", "-q", "origin", "fix/both")
	run(t, dir, "fetch", "-q")
	run(t, dir, "branch", "-q", "--track", "fix/both", "origin/fix/both")
	rs, err := RemoteBranches(ctx, dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Branch{}
	for _, b := range rs {
		by[b.Name] = b
	}
	if _, ok := by["origin/HEAD"]; ok {
		t.Fatalf("origin/HEAD listed: %+v", rs)
	}
	if b := by["origin/feat/remote"]; b.Local != "" || b.Ahead != 1 || b.Behind != 0 || b.Author != "Ana" {
		t.Fatalf("feat/remote = %+v", b)
	}
	if b := by["origin/fix/both"]; b.Local != "fix/both" {
		t.Fatalf("fix/both = %+v", b)
	}
	if b := by["origin/main"]; b.Local != "main" {
		t.Fatalf("main = %+v", b)
	}
}
