package devstate

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Hunk is a diff block, in the shape the UI's diffBlock draws (the same fields as store.Hunk).
type Hunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// Diff is the uncommitted change of one file: against HEAD, or the whole file as added when git does not track it.
type Diff struct {
	Path      string `json:"path"`
	Hunks     []Hunk `json:"hunks"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
}

// MaxDiffBytes: a bigger diff is cut (Truncated) rather than sent whole.
const MaxDiffBytes = 1 << 20

// FileDiff: the working tree's change of path (repo-relative, as Changes gives it) against HEAD. dir is any folder in
// the repo. The caller checks that path is one of the changed files.
func FileDiff(ctx context.Context, dir, path string) (Diff, error) {
	d := Diff{Path: path, Hunks: []Hunk{}}
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return d, err
	}
	out := ""
	if _, err := git(ctx, top, "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		out, err = Git(ctx, top, GitTimeout, "diff", "HEAD", "--no-color", "--no-ext-diff", "-U3", "--", path)
		if err != nil {
			return d, err
		}
	}
	if strings.TrimSpace(out) == "" {
		// untracked (or a repo with no commit yet): the file as it is now, all added. --no-index exits 1 when the
		// files differ, so its error counts only without output.
		if st, err := os.Stat(filepath.Join(top, path)); err != nil || st.IsDir() {
			return d, nil
		}
		out, err = Git(ctx, top, GitTimeout, "diff", "--no-index", "--no-color", "--no-ext-diff", "--", os.DevNull, path)
		if err != nil && out == "" {
			return d, err
		}
	}
	if len(out) > MaxDiffBytes {
		out, d.Truncated = out[:MaxDiffBytes], true
		if i := strings.LastIndexByte(out, '\n'); i >= 0 {
			out = out[:i+1]
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") {
			d.Binary = true
			return d, nil
		}
	}
	d.Hunks = parseHunks(out)
	return d, nil
}

// parseHunks reads the hunks of a unified diff: "@@ -a[,b] +c[,d] @@" then the +, -, space and "\" lines.
func parseHunks(out string) []Hunk {
	hunks := []Hunk{}
	var cur *Hunk
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "@@ ") {
			h := Hunk{Lines: []string{}}
			f := strings.Fields(line)
			if len(f) >= 3 {
				h.OldStart, h.OldLines = rangeOf(f[1])
				h.NewStart, h.NewLines = rangeOf(f[2])
			}
			hunks = append(hunks, h)
			cur = &hunks[len(hunks)-1]
			continue
		}
		if cur == nil || line == "" {
			continue
		}
		switch line[0] {
		case '+', '-', ' ', '\\':
			cur.Lines = append(cur.Lines, line)
		default:
			cur = nil // the next file's header
		}
	}
	return hunks
}

// rangeOf: "-3,2" / "+3" -> 3, 2 / 3, 1.
func rangeOf(s string) (start, n int) {
	s = strings.TrimLeft(s, "+-")
	a, b, ok := strings.Cut(s, ",")
	start, _ = strconv.Atoi(a)
	n = 1
	if ok {
		n, _ = strconv.Atoi(b)
	}
	return start, n
}
