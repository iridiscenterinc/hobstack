// Package devstate reads a project folder's git and Docker Compose state through the user's own git / docker CLIs
// and builds the compose commands HobStack runs for the status bar. Every command is an argv list run without a
// shell. No HTTP, no store.
package devstate

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// GitTimeout is the limit of one read-only git call.
const GitTimeout = 5 * time.Second

// MaxBranches and MaxChanges cap the lists the panel shows.
const (
	MaxBranches = 30
	MaxChanges  = 200
)

// GitState is a folder's git summary, as the bar shows it.
type GitState struct {
	Repo        bool   `json:"repo"`
	Toplevel    string `json:"toplevel"`
	Branch      string `json:"branch"` // the short hash when Detached
	Detached    bool   `json:"detached"`
	Upstream    string `json:"upstream"` // e.g. origin/main; "" = nothing on remote
	HasUpstream bool   `json:"hasUpstream"`
	Ahead       int    `json:"ahead"` // vs the upstream
	Behind      int    `json:"behind"`
	Base        string `json:"base"` // origin/HEAD's branch, else main, else master; "" = none
	BaseAhead   int    `json:"baseAhead"`
	BaseBehind  int    `json:"baseBehind"`
	Worktree    string `json:"worktree"` // "main worktree" | "worktree of <path>"
	Changed     int    `json:"changed"`  // changed files (all of them, not capped)
	Added       int    `json:"added"`    // + lines of the changed files
	Deleted     int    `json:"deleted"`
	Err         string `json:"error,omitempty"`
}

// Branch is a local branch in the Git panel.
type Branch struct {
	Name       string    `json:"name"`
	Current    bool      `json:"current"`
	Ahead      int       `json:"ahead"`
	Behind     int       `json:"behind"`
	VsUpstream bool      `json:"vsUpstream"` // the base branch compares to its upstream, the others to the base
	Upstream   string    `json:"upstream"`
	Author     string    `json:"author"`
	When       time.Time `json:"when"`
	Local      string    `json:"local,omitempty"` // a remote branch: the local branch that tracks it or has its name
}

// FileChange is a changed file of the working tree.
type FileChange struct {
	Letter  string `json:"letter"` // M A D R ?
	Path    string `json:"path"`   // relative to the repo root
	Rel     string `json:"rel"`    // relative to the folder; "" = outside it (the folder is a subfolder of the repo)
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// Git runs git in dir with the given timeout. GIT_OPTIONAL_LOCKS=0: status does not take index.lock under a
// working agent. The error carries the last line git wrote to stderr.
func Git(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=off"}, args...)...)
	cmd.Dir = dir
	cmd.Env = gitEnv("GIT_OPTIONAL_LOCKS=0")
	bounded(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return out.String(), errors.New("git " + args[0] + " took too long")
		}
		if line := lastLine(errb.String()); line != "" {
			return out.String(), errors.New(line)
		}
		return out.String(), err
	}
	return out.String(), nil
}

// lastLine is the last non-empty line of s.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n\t "), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := Git(ctx, dir, GitTimeout, args...)
	return strings.TrimSpace(out), err
}

// Toplevel is the repo's root of dir (the guard key), else the cleaned dir.
func Toplevel(dir string) string {
	if out, err := git(context.Background(), dir, "rev-parse", "--show-toplevel"); err == nil && out != "" {
		return filepath.Clean(out)
	}
	return filepath.Clean(dir)
}

// counts runs rev-list --left-right --count a...b: commits only in a, only in b.
func counts(ctx context.Context, dir, a, b string) (int, int, bool) {
	out, err := git(ctx, dir, "rev-list", "--left-right", "--count", a+"..."+b)
	if err != nil {
		return 0, 0, false
	}
	f := strings.Fields(out)
	if len(f) != 2 {
		return 0, 0, false
	}
	x, _ := strconv.Atoi(f[0])
	y, _ := strconv.Atoi(f[1])
	return x, y, true
}

// baseBranch: origin/HEAD's branch, else a local main, else master; "" = none.
func baseBranch(ctx context.Context, dir string) string {
	if out, err := git(ctx, dir, "symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		return strings.TrimPrefix(out, "origin/")
	}
	for _, b := range []string{"main", "master"} {
		if _, err := git(ctx, dir, "show-ref", "--verify", "-q", "refs/heads/"+b); err == nil {
			return b
		}
	}
	return ""
}

// ReadGit reads the folder's summary. A folder that is not a repo (or no git at all) is Repo=false, not an error.
func ReadGit(ctx context.Context, dir string) GitState {
	var s GitState
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return s
	}
	s.Repo, s.Toplevel = true, filepath.Clean(top)
	if b, err := git(ctx, dir, "symbolic-ref", "--short", "-q", "HEAD"); err == nil && b != "" {
		s.Branch = b
	} else if h, err := git(ctx, dir, "rev-parse", "--short", "HEAD"); err == nil {
		s.Branch, s.Detached = h, true
	}
	if up, err := git(ctx, dir, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); err == nil && up != "" {
		s.Upstream, s.HasUpstream = up, true
		s.Ahead, s.Behind, _ = counts(ctx, dir, "HEAD", "@{u}")
	}
	s.Base = baseBranch(ctx, dir)
	switch {
	case s.Base == "":
	case s.Base == s.Branch:
		s.BaseAhead, s.BaseBehind = s.Ahead, s.Behind
	default:
		s.BaseAhead, s.BaseBehind, _ = counts(ctx, dir, "HEAD", s.Base)
	}
	s.Worktree = worktreeLabel(ctx, dir)
	files, total, err := changes(ctx, dir, -1)
	if err != nil {
		s.Err = err.Error()
	}
	s.Changed = total
	for _, f := range files {
		s.Added += f.Added
		s.Deleted += f.Deleted
	}
	return s
}

// worktreeLabel: "main worktree", or "worktree of <main worktree path>" for a linked worktree.
func worktreeLabel(ctx context.Context, dir string) string {
	gitDir, err1 := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir")
	common, err2 := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err1 != nil || err2 != nil || filepath.Clean(gitDir) == filepath.Clean(common) {
		return "main worktree"
	}
	return "worktree of " + filepath.Dir(filepath.Clean(common))
}

// Branches lists the local branches (the current one first, then the most recent commit first; max 30) with ahead
// / behind: the base branch against its upstream, the others against the base.
func Branches(ctx context.Context, dir, base string) ([]Branch, error) {
	out, err := git(ctx, dir, "for-each-ref", "--sort=-committerdate", "--count="+strconv.Itoa(MaxBranches),
		"--format=%(refname:short)%00%(HEAD)%00%(upstream:short)%00%(authorname)%00%(committerdate:iso-strict)", "refs/heads")
	if err != nil {
		return nil, err
	}
	bs := []Branch{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 5 {
			continue
		}
		b := Branch{Name: f[0], Current: f[1] == "*", Upstream: f[2], Author: f[3]}
		b.When, _ = time.Parse(time.RFC3339, f[4])
		switch {
		case b.Name == base && b.Upstream != "":
			b.VsUpstream = true
			b.Ahead, b.Behind, _ = counts(ctx, dir, b.Name, b.Upstream)
		case base != "" && b.Name != base:
			b.Ahead, b.Behind, _ = counts(ctx, dir, b.Name, base)
		}
		bs = append(bs, b)
	}
	sort.SliceStable(bs, func(i, j int) bool { return bs[i].Current && !bs[j].Current })
	return bs, nil
}

// MaxRemoteBranches: the remote branches listed (the most recent commits first).
const MaxRemoteBranches = 50

// RemoteBranches lists the remote-tracking branches (origin/x, as of the last fetch), the most recent first, each with
// ↑ / ↓ against the base and the local branch that tracks it (or has its name). <remote>/HEAD is left out.
func RemoteBranches(ctx context.Context, dir, base string) ([]Branch, error) {
	locals := map[string]string{} // upstream or own name -> local branch
	if out, err := git(ctx, dir, "for-each-ref", "--format=%(refname:short)%00%(upstream:short)", "refs/heads"); err == nil {
		for _, line := range strings.Split(out, "\n") {
			name, up, _ := strings.Cut(line, "\x00")
			if up != "" {
				locals[up] = name
			}
		}
		for _, line := range strings.Split(out, "\n") {
			name, _, _ := strings.Cut(line, "\x00")
			if name != "" {
				locals["\x00"+name] = name
			}
		}
	}
	out, err := git(ctx, dir, "for-each-ref", "--sort=-committerdate", "--count="+strconv.Itoa(MaxRemoteBranches+5),
		"--format=%(refname:short)%00%(symref)%00%(authorname)%00%(committerdate:iso-strict)", "refs/remotes")
	if err != nil {
		return nil, err
	}
	bs := []Branch{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Split(line, "\x00")
		if len(f) != 4 || f[1] != "" || !strings.Contains(f[0], "/") { // <remote>/HEAD (a symref) or a bare remote name
			continue
		}
		b := Branch{Name: f[0], Author: f[2]}
		b.When, _ = time.Parse(time.RFC3339, f[3])
		_, short, _ := strings.Cut(b.Name, "/")
		if l, ok := locals[b.Name]; ok {
			b.Local = l
		} else if l, ok := locals["\x00"+short]; ok {
			b.Local = l
		}
		if base != "" {
			b.Ahead, b.Behind, _ = counts(ctx, dir, b.Name, base)
		}
		bs = append(bs, b)
		if len(bs) == MaxRemoteBranches {
			break
		}
	}
	return bs, nil
}

// Changes lists the working tree's changed files (max 200) and their total count.
func Changes(ctx context.Context, dir string) ([]FileChange, int, error) {
	return changes(ctx, dir, MaxChanges)
}

// changes: limit < 0 = every file (for the summary's line counts).
func changes(ctx context.Context, dir string, limit int) ([]FileChange, int, error) {
	out, err := Git(ctx, dir, GitTimeout, "status", "--porcelain=v1", "-z")
	if err != nil {
		return nil, 0, err
	}
	files := []FileChange{}
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		r := recs[i]
		if len(r) < 4 {
			continue
		}
		x, y, path := r[0], r[1], r[3:]
		if x == 'R' || x == 'C' {
			i++ // the original path follows
		}
		files = append(files, FileChange{Letter: letter(x, y), Path: path})
	}
	prefix, _ := git(ctx, dir, "rev-parse", "--show-prefix") // the folder inside the repo, "sub/" or ""
	for i := range files {
		if strings.HasPrefix(files[i].Path, prefix) {
			files[i].Rel = strings.TrimPrefix(files[i].Path, prefix)
		}
	}
	stats := numstat(ctx, dir)
	for i := range files {
		if st, ok := stats[files[i].Path]; ok {
			files[i].Added, files[i].Deleted = st[0], st[1]
		} else if files[i].Letter == "?" && files[i].Rel != "" {
			files[i].Added = countLines(filepath.Join(dir, files[i].Rel))
		}
	}
	total := len(files)
	if limit >= 0 && len(files) > limit {
		files = files[:limit]
	}
	return files, total, nil
}

func letter(x, y byte) string {
	c := x
	if c == ' ' {
		c = y
	}
	switch c {
	case '?':
		return "?"
	case 'A', 'D', 'R':
		return string(c)
	case 'C':
		return "A"
	default:
		return "M"
	}
}

// numstat: path -> [added, deleted] against HEAD (staged and not); empty in a repo with no commits.
func numstat(ctx context.Context, dir string) map[string][2]int {
	m := map[string][2]int{}
	out, err := Git(ctx, dir, GitTimeout, "diff", "--numstat", "-z", "HEAD")
	if err != nil {
		return m
	}
	recs := strings.Split(out, "\x00")
	for i := 0; i < len(recs); i++ {
		f := strings.SplitN(recs[i], "\t", 3)
		if len(f) != 3 {
			continue
		}
		a, _ := strconv.Atoi(f[0]) // "-" for binary files = 0
		d, _ := strconv.Atoi(f[1])
		path := f[2]
		if path == "" && i+2 < len(recs) { // a rename: old and new path follow
			path = recs[i+2]
			i += 2
		}
		m[path] = [2]int{a, d}
	}
	return m
}

// countLines counts the lines of a new (untracked) file, up to 256 KB; bigger or binary = 0.
func countLines(path string) int {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 256<<10 {
		return 0
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 256<<10)
	for sc.Scan() {
		if bytes.IndexByte(sc.Bytes(), 0) >= 0 {
			return 0
		}
		n++
	}
	return n
}

// CurrentBranch is the folder's checked-out branch ("" = not a repo, detached or unknown); one fast git call.
func CurrentBranch(dir string) string {
	b, err := git(context.Background(), dir, "symbolic-ref", "--short", "-q", "HEAD")
	if err != nil {
		return ""
	}
	return b
}

// GitOutput runs a git action and returns its stdout and stderr together (pull / push write their progress to
// stderr), with the error of a non-zero exit.
func GitOutput(ctx context.Context, dir string, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.quotepath=off"}, args...)...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	bounded(cmd)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return string(out), errors.New("git " + args[0] + " took too long")
	}
	return string(out), err
}
