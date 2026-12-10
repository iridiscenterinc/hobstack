package prompt

import (
	"fmt"
	"strings"
	"testing"

	"hobstack/internal/store"
)

func TestMemoryIndexEmpty(t *testing.T) {
	if got := MemoryIndex(nil, true, ""); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestMemoryIndexLines(t *testing.T) {
	list := []store.Memory{
		{Key: "api.auth", Summary: "tokens live in Redis", Locked: true, AuthorName: "You"},
		{Key: "ui.dates", Summary: "show dates as DD.MM.YYYY", AuthorName: "Backend Bob", TaskRef: "T-212"},
	}
	got := MemoryIndex(list, true, "")
	want := "Project memory (decisions and facts saved by the team; read the full text with mcp__team__recall):\n" +
		"- api.auth: tokens live in Redis (locked, You)\n" +
		"- ui.dates: show dates as DD.MM.YYYY (Backend Bob, T-212)"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if got := MemoryIndex(list, false, ""); !strings.HasPrefix(got, "Project memory (decisions and facts saved by the team):\n") ||
		strings.Contains(got, "recall") {
		t.Fatalf("no tools: %s", got)
	}
}

func TestMemoryIndexLimits(t *testing.T) {
	var list []store.Memory
	for i := 0; i < 50; i++ {
		list = append(list, store.Memory{Key: fmt.Sprintf("k%d", i), Summary: "short", AuthorName: "A"})
	}
	got := MemoryIndex(list, true, "")
	lines := strings.Split(got, "\n")
	if len(lines) != 1+40+1 || lines[41] != "- ... 10 more: search with mcp__team__search_memory" {
		t.Fatalf("%d lines, last %q", len(lines), lines[len(lines)-1])
	}
	// long, multi-byte summaries: the 3000-character limit
	list = nil
	for i := 0; i < 40; i++ {
		list = append(list, store.Memory{Key: fmt.Sprintf("k%d", i), Summary: strings.Repeat("ș", 140), AuthorName: "A"})
	}
	got = MemoryIndex(list, false, "")
	if n := len([]rune(got)); n > 3000 {
		t.Fatalf("%d characters", n)
	}
	lines = strings.Split(got, "\n")
	shown := len(lines) - 2
	if want := fmt.Sprintf("- ... %d more", 40-shown); lines[len(lines)-1] != want {
		t.Fatalf("last %q, want %q", lines[len(lines)-1], want)
	}
}

func TestSystemHasMemoryRule(t *testing.T) {
	for _, l := range []Links{{BossName: "Atlas"}, {BossName: "Atlas", IsLead: true}, {IsLead: true}, {}} {
		if got := System(proj, store.Agent{Name: "A"}, l); !strings.Contains(got, "Project memory holds decisions") {
			t.Fatalf("%+v: no memory rule", l)
		}
	}
}

func TestMemoryIndexShown(t *testing.T) {
	if n := MemoryIndexShown(nil); n != 0 {
		t.Fatalf("empty: %d", n)
	}
	var list []store.Memory
	for i := 0; i < 50; i++ {
		list = append(list, store.Memory{Key: fmt.Sprintf("k%d", i), Summary: "short", AuthorName: "A"})
	}
	if n := MemoryIndexShown(list); n != 40 {
		t.Fatalf("lines limit: %d", n)
	}
	list = list[:3]
	if n := MemoryIndexShown(list); n != 3 {
		t.Fatalf("all fit: %d", n)
	}
	// the same number as the rows of MemoryIndex (the variant with tools)
	list = nil
	for i := 0; i < 40; i++ {
		list = append(list, store.Memory{Key: fmt.Sprintf("k%d", i), Summary: strings.Repeat("ș", 140), AuthorName: "A"})
	}
	lines := strings.Split(MemoryIndex(list, true, ""), "\n")
	if n := MemoryIndexShown(list); n != len(lines)-2 || n >= 40 {
		t.Fatalf("shown %d, index lines %d", n, len(lines)-2)
	}
}

func TestLessonsPrefix(t *testing.T) {
	if got := LessonsPrefix("Forge"); got != "lessons.forge." {
		t.Fatalf("%q", got)
	}
	if got := LessonsPrefix("Backend Bob"); got != "lessons.backend-bob." {
		t.Fatalf("%q", got)
	}
	long := LessonsPrefix(strings.Repeat("abcdefghij", 4))
	if long != "lessons.abcdefghijabcdefghij." {
		t.Fatalf("%q", long)
	}
	// it also trims the trailing "-" / "."
	if got := LessonsPrefix("Aaaaaaaaaaaaaaaaaaa b"); got != "lessons.aaaaaaaaaaaaaaaaaaa." {
		t.Fatalf("%q", got)
	}
}

func TestMemoryIndexOwnLessonsFirst(t *testing.T) {
	list := []store.Memory{
		{Key: "api.auth", Summary: "a", Locked: true, AuthorName: "You"},
		{Key: "ui.dates", Summary: "b", AuthorName: "X"},
		{Key: "lessons.forge.tests", Summary: "c", AuthorName: "Forge"},
		{Key: "lessons.rook.x", Summary: "d", AuthorName: "Rook"},
	}
	got := MemoryIndex(list, true, "Forge")
	i := func(k string) int { return strings.Index(got, k+":") }
	if !(i("api.auth") < i("lessons.forge.tests") && i("lessons.forge.tests") < i("ui.dates") && i("ui.dates") < i("lessons.rook.x")) {
		t.Fatalf("order:\n%s", got)
	}
	if MemoryIndex(list, true, "") != MemoryIndex(list, true, "Nobody") {
		t.Fatal("no own lessons = original order")
	}
}

func TestTaskTurnLessonLine(t *testing.T) {
	task := store.Task{Number: 3, Title: "Parser", Feedback: "Add tests."}
	got := TaskTurn(TurnContext{AgentName: "Forge"}, task, nil, nil, nil)
	line := "When you have fixed it: if this feedback is a rule that applies to other tasks too (not just this one), save it with mcp__team__remember under lessons.forge.<topic>."
	if !strings.Contains(got, "Feedback on the previous attempt:\nAdd tests.") || !strings.Contains(got, line) ||
		strings.Index(got, line) < strings.Index(got, "Add tests.") {
		t.Fatalf("%s", got)
	}
	task.Feedback = ""
	if got := TaskTurn(TurnContext{AgentName: "Forge"}, task, nil, nil, nil); strings.Contains(got, "lessons.") {
		t.Fatalf("%s", got)
	}
}

func TestMemoryIndexSkipsCode(t *testing.T) {
	rules := []store.Memory{
		{Key: "api.auth", Summary: "tokens live in Redis", Locked: true, AuthorName: "You"},
		{Key: "lessons.bob.x", Summary: "run tests first", AuthorName: "Bob"},
		{Key: "ui.dates", Summary: "show dates as DD.MM.YYYY", AuthorName: "Backend Bob", TaskRef: "T-212"},
	}
	// Golden captured from the implementation before code notes.
	golden := "Project memory (decisions and facts saved by the team; read the full text with mcp__team__recall):\n" +
		"- api.auth: tokens live in Redis (locked, You)\n" +
		"- lessons.bob.x: run tests first (Bob)\n" +
		"- ui.dates: show dates as DD.MM.YYYY (Backend Bob, T-212)"
	if got := MemoryIndex(rules, true, "Bob"); got != golden {
		t.Fatalf("rules only changed:\n%s", got)
	}
	mixed := []store.Memory{rules[0], {Key: "billing.flow", Summary: "invoice flow", Kind: store.MemoryKindCode, AuthorName: "Bob"}, rules[1], rules[2]}
	got := MemoryIndex(mixed, true, "Bob")
	if got != golden || strings.Contains(got, "billing") {
		t.Fatalf("code note in the index:\n%s", got)
	}
	if n := MemoryIndexShown(mixed); n != 3 {
		t.Fatalf("shown = %d", n)
	}
	onlyCode := mixed[1:2]
	if got := MemoryIndex(onlyCode, true, ""); got != "" {
		t.Fatalf("only code notes: %q", got)
	}
}

func codeNote(key string, paths ...store.NotePath) store.Memory {
	return store.Memory{Key: key, Summary: "summary of " + key, Kind: store.MemoryKindCode, Paths: paths}
}

func TestCodeNoteAreas(t *testing.T) {
	if got := CodeNoteAreas([]store.Memory{{Key: "a.b", Summary: "x"}}); got != "" {
		t.Fatalf("rules only: %q", got)
	}
	var notes []store.Memory
	for _, k := range []string{"auth.a", "billing.a", "billing.b", "billing.c", "auth.b", "zeta.x", "import"} {
		notes = append(notes, codeNote(k))
	}
	want := "Code notes (how the code works; search with mcp__team__search_memory, by words or a file path): billing (3), auth (2), import (1), zeta (1)"
	if got := CodeNoteAreas(notes); got != want {
		t.Fatalf("got %q", got)
	}
	notes = nil
	for i := 0; i < 60; i++ {
		notes = append(notes, codeNote(fmt.Sprintf("area%02d.x", i)))
	}
	got := CodeNoteAreas(notes)
	shown := strings.Count(got, " (1)")
	wantEnd := fmt.Sprintf(", +%d more areas", 60-shown)
	if n := len([]rune(got)); n > 300 || !strings.HasSuffix(got, wantEnd) || shown < 5 {
		t.Fatalf("bad cut (%d runes, %d shown, want suffix %q): %s", n, shown, wantEnd, got)
	}
}

func TestHowCodeNotesNamesTools(t *testing.T) {
	for _, w := range []string{"mcp__team__search_memory", "mcp__team__remember", "mcp__team__recall", `kind "code"`, "paths"} {
		if !strings.Contains(howCodeNotes, w) {
			t.Errorf("howCodeNotes lacks %q", w)
		}
	}
}

func TestCodeNotesForTask(t *testing.T) {
	f := func(p string) store.NotePath { return store.NotePath{Folder: 1, Path: p} }
	a := codeNote("billing.flow", f("app/billing"))
	a.ID = 1
	b := codeNote("misc.words", f("x.go"))
	b.ID = 2
	b.Summary = "invoice export pipeline"
	c := codeNote("one.word", f("y.go"))
	c.ID = 3
	c.Summary = "invoice only"
	if got := CodeNotesForTask([]store.Memory{c}, nil, nil, "Fix invoice", ""); got != "" {
		t.Fatalf("one word qualified: %q", got)
	}
	got := CodeNotesForTask([]store.Memory{b, a, c}, map[int64]bool{1: true},
		[]store.NotePath{f("app/billing/pdf.go")}, "Fix the invoice export", "this should work")
	want := "Code notes that may help with this task (read with mcp__team__recall):\n" +
		"- billing.flow: summary of billing.flow (possibly stale)\n" +
		"- misc.words: invoice export pipeline"
	if got != want {
		t.Fatalf("got:\n%s", got)
	}
	// stop words alone never match
	d := codeNote("s.t")
	d.Summary = "this should make that work with from when into"
	if got := CodeNotesForTask([]store.Memory{d}, nil, nil, "this should make that", "work with from when into"); got != "" {
		t.Fatalf("stop words matched: %q", got)
	}
	// max 5, rules ignored
	var many []store.Memory
	for i := 0; i < 8; i++ {
		n := codeNote(fmt.Sprintf("k.%d", i), f("app/billing"))
		n.ID = int64(10 + i)
		many = append(many, n)
	}
	many = append(many, store.Memory{Key: "r.rule", Summary: "billing rule", Kind: store.MemoryKindRule})
	got = CodeNotesForTask(many, nil, []store.NotePath{f("app/billing/a.go")}, "t", "")
	if n := strings.Count(got, "\n- "); n != 5 || strings.Contains(got, "r.rule") {
		t.Fatalf("got %d lines:\n%s", n, got)
	}
}
