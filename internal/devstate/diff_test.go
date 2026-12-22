package devstate

import (
	"strings"
	"testing"
)

func TestFileDiffModified(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "app/a.go", "package a\n\nfunc A() {}\n", "a")
	write(t, dir, "app/a.go", "package a\n\nfunc A() { b() }\n")
	d, err := FileDiff(ctx, dir, "app/a.go")
	if err != nil {
		t.Fatal(err)
	}
	if d.Binary || d.Truncated || len(d.Hunks) != 1 {
		t.Fatalf("diff = %+v", d)
	}
	h := d.Hunks[0]
	if h.OldStart != 1 || h.NewStart != 1 || strings.Join(h.Lines, "|") != " package a| |-func A() {}|+func A() { b() }" {
		t.Fatalf("hunk = %+v", h)
	}
}

func TestFileDiffUntrackedAndDeleted(t *testing.T) {
	dir, _ := newRepo(t)
	write(t, dir, "new.txt", "one\ntwo\n")
	d, err := FileDiff(ctx, dir, "new.txt")
	if err != nil || len(d.Hunks) != 1 || strings.Join(d.Hunks[0].Lines, "|") != "+one|+two" {
		t.Fatalf("untracked: %+v %v", d, err)
	}
	run(t, dir, "rm", "-q", "README.md")
	d, err = FileDiff(ctx, dir, "README.md")
	if err != nil || len(d.Hunks) != 1 || strings.Join(d.Hunks[0].Lines, "|") != "-hi" {
		t.Fatalf("deleted: %+v %v", d, err)
	}
}

func TestFileDiffFromSubfolderAndBinary(t *testing.T) {
	dir, _ := newRepo(t)
	commit(t, dir, "backend/x.go", "package x\n", "x")
	write(t, dir, "backend/x.go", "package y\n")
	// the project folder is a subfolder of the repo: the path is the repo-relative one git status gives
	d, err := FileDiff(ctx, dir+"/backend", "backend/x.go")
	if err != nil || len(d.Hunks) != 1 || strings.Join(d.Hunks[0].Lines, "|") != "-package x|+package y" {
		t.Fatalf("subfolder: %+v %v", d, err)
	}
	write(t, dir, "img.bin", "a\x00b")
	if d, err := FileDiff(ctx, dir, "img.bin"); err != nil || !d.Binary {
		t.Fatalf("binary: %+v %v", d, err)
	}
}

func TestParseDiffHunks(t *testing.T) {
	out := "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -3 +3,2 @@ func\n-a\n+b\n+c\n\\ No newline at end of file\n"
	hs := parseHunks(out)
	if len(hs) != 1 || hs[0].OldStart != 3 || hs[0].OldLines != 1 || hs[0].NewLines != 2 || len(hs[0].Lines) != 4 {
		t.Fatalf("%+v", hs)
	}
}
