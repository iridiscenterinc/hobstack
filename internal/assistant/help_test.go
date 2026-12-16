package assistant

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// helpFiles: the .md pages on disk (the embedded ones must be the same set).
func helpFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("help")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".md") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestHelpTopicsHaveTitles(t *testing.T) {
	files := helpFiles(t)
	for _, name := range files {
		data, err := fs.ReadFile(os.DirFS("help"), name)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(data), "\n")
		if !strings.HasPrefix(lines[0], "# ") || strings.TrimSpace(lines[0][2:]) == "" {
			t.Errorf("%s: the first line must be '# <Title>', got %q", name, lines[0])
		}
		summary := ""
		for _, l := range lines[1:] {
			if strings.TrimSpace(l) != "" {
				summary = strings.TrimSpace(l)
				break
			}
		}
		if summary == "" || strings.HasPrefix(summary, "#") {
			t.Errorf("%s: no one-line summary after the title", name)
		}
	}
	topics := HelpTopics()
	if len(topics) != len(files) {
		t.Fatalf("HelpTopics() = %d topics, %d files in help/", len(topics), len(files))
	}
	for i, tp := range topics {
		if tp.Title == "" || tp.Summary == "" {
			t.Errorf("topic %q: empty title or summary", tp.Key)
		}
		if i > 0 && topics[i-1].Key >= tp.Key {
			t.Errorf("HelpTopics() not sorted by key: %q before %q", topics[i-1].Key, tp.Key)
		}
		text, err := ReadHelp(tp.Key)
		if err != nil || !strings.HasPrefix(text, "# ") {
			t.Errorf("ReadHelp(%q) = %q, %v", tp.Key, text, err)
		}
	}
	if _, err := ReadHelp("nope"); err == nil || !strings.Contains(err.Error(), "troubleshooting") {
		t.Errorf("ReadHelp(nope) should fail and list the topics, got %v", err)
	}
}

var helpLinkRE = regexp.MustCompile(`#/[a-z0-9/{}?=&._-]+`)

func TestHelpLinksAreKnownRoutes(t *testing.T) {
	known := map[string]bool{}
	for _, r := range Routes() {
		if r.Route == "" || r.Page == "" || r.What == "" {
			t.Errorf("incomplete route entry %+v", r)
		}
		if known[r.Route] {
			t.Errorf("duplicate route %q", r.Route)
		}
		known[r.Route] = true
	}
	for _, tp := range HelpTopics() {
		text, _ := ReadHelp(tp.Key)
		for _, link := range helpLinkRE.FindAllString(text, -1) {
			if !known[link] {
				t.Errorf("%s.md names %q, which is not in routes.json", tp.Key, link)
			}
		}
	}
}

// --- the router check: app.js's route regexps, translated to Go ---

// jsPatterns: the source of every `pattern: /.../` regex literal in app.js. A "pattern:" that is not followed by a
// literal fails the test, so a new kind of route cannot be skipped silently.
func jsPatterns(t *testing.T, src string) []string {
	t.Helper()
	var out []string
	rest := src
	for {
		i := strings.Index(rest, "pattern:")
		if i < 0 {
			break
		}
		rest = strings.TrimLeft(rest[i+len("pattern:"):], " \t")
		if !strings.HasPrefix(rest, "/") {
			t.Fatalf("app.js: a pattern that is not a regex literal: %.40q", rest)
		}
		escaped, inClass, end := false, false, -1
		for j := 1; j < len(rest); j++ {
			c := rest[j]
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '[':
				inClass = true
			case c == ']':
				inClass = false
			case c == '/' && !inClass:
				end = j
			}
			if end > 0 {
				break
			}
		}
		if end < 0 {
			t.Fatalf("app.js: unterminated regex literal: %.40q", rest)
		}
		if flags := rest[end+1:]; flags != "" && flags[0] >= 'a' && flags[0] <= 'z' {
			t.Fatalf("app.js: regex flags are not handled: %.40q", rest)
		}
		out = append(out, rest[1:end])
		rest = rest[end+1:]
	}
	if len(out) == 0 {
		t.Fatal("app.js: no route patterns found")
	}
	return out
}

// jsToGo translates a JS regex source into Go regexp syntax. It knows only the constructs the router uses and fails
// on anything else (lookarounds, backreferences, flags, unknown escapes), so a change in app.js breaks this test.
func jsToGo(t *testing.T, js string) string {
	t.Helper()
	var b strings.Builder
	inClass := false
	for i := 0; i < len(js); i++ {
		c := js[i]
		switch {
		case c == '\\':
			if i+1 >= len(js) {
				t.Fatalf("pattern %q: trailing backslash", js)
			}
			i++
			switch e := js[i]; e {
			case '/':
				b.WriteByte('/')
			case '.', '?', '+', '*', '(', ')', '[', ']', '$', '^', '-':
				b.WriteByte('\\')
				b.WriteByte(e)
			case 'd', 'w':
				b.WriteByte('\\')
				b.WriteByte(e)
			default:
				t.Fatalf("pattern %q: escape \\%c is not handled by the translator", js, e)
			}
		case inClass:
			if c == ']' {
				inClass = false
			} else if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("^-/.&_", c) >= 0) {
				t.Fatalf("pattern %q: %q inside a character class is not handled", js, c)
			}
			b.WriteByte(c)
		case c == '[':
			inClass = true
			b.WriteByte(c)
		case c == '(':
			if strings.HasPrefix(js[i:], "(?") && !strings.HasPrefix(js[i:], "(?:") {
				t.Fatalf("pattern %q: group %q is not handled", js, js[i:min(i+4, len(js))])
			}
			if strings.HasPrefix(js[i:], "(?:") {
				b.WriteString("(?:")
				i += 2
				continue
			}
			b.WriteByte(c)
		case strings.IndexByte("^$)|?+*.", c) >= 0:
			b.WriteByte(c)
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("#/-_=&", c) >= 0:
			b.WriteByte(c)
		default:
			t.Fatalf("pattern %q: %q is not handled by the translator", js, c)
		}
	}
	if inClass {
		t.Fatalf("pattern %q: unterminated character class", js)
	}
	return b.String()
}

// listIn: the quoted keys of a JS array literal that starts at marker (e.g. `const ALL_TABS = [`).
func listIn(t *testing.T, src, marker string, item *regexp.Regexp) map[string]bool {
	t.Helper()
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("%q not found", marker)
	}
	block := src[i:]
	if j := strings.Index(block, "];"); j > 0 {
		block = block[:j]
	}
	out := map[string]bool{}
	for _, m := range item.FindAllStringSubmatch(block, -1) {
		out[m[1]] = true
	}
	if len(out) == 0 {
		t.Fatalf("no entries found after %q", marker)
	}
	return out
}

func readJS(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("../web/static/js/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

var placeholderRE = regexp.MustCompile(`\{(project|task|item|agent|topic)\}`)

func TestRoutesMatchTheRouter(t *testing.T) {
	var router []*regexp.Regexp
	for _, js := range jsPatterns(t, readJS(t, "app.js")) {
		re, err := regexp.Compile(jsToGo(t, js))
		if err != nil {
			t.Fatalf("pattern %q: %v", js, err)
		}
		router = append(router, re)
	}
	workspace := router[len(router)-1] // the project page: #/p/<id>[/section...]
	if !strings.HasPrefix(workspace.String(), "^#/p/") {
		t.Fatalf("the last route is expected to be the project page, got %s", workspace)
	}
	tabs := listIn(t, readJS(t, "workspace.js"), "const ALL_TABS = [", regexp.MustCompile(`id: "([a-z]+)"`))
	sections := listIn(t, readJS(t, "settings.js"), "export const SETTINGS_SECTIONS = [", regexp.MustCompile(`\["([a-z]+)", "`))
	formTabs := listIn(t, readJS(t, "projects.js"), "const FORM_TABS = [", regexp.MustCompile(`\["([a-z]+)", "`))
	for _, r := range Routes() {
		if leftover := strings.ContainsAny(placeholderRE.ReplaceAllString(r.Route, ""), "{}"); leftover {
			t.Errorf("%q: unknown placeholder", r.Route)
		}
		concrete := placeholderRE.ReplaceAllString(r.Route, "1")
		var first *regexp.Regexp // the router takes the first match
		for _, re := range router {
			if re.MatchString(concrete) {
				first = re
				break
			}
		}
		if first == nil {
			t.Errorf("%q (%s) matches no route in app.js", r.Route, concrete)
			continue
		}
		if first == workspace {
			parts := strings.Split(strings.TrimPrefix(concrete, "#/p/1"), "/")
			if len(parts) > 1 && !tabs[parts[1]] {
				t.Errorf("%q: %q is not a project section (workspace.js ALL_TABS)", r.Route, parts[1])
			}
		}
		if s, ok := strings.CutPrefix(concrete, "#/settings/"); ok && !sections[s] {
			t.Errorf("%q: %q is not a Settings section (settings.js SETTINGS_SECTIONS)", r.Route, s)
		}
		if _, tab, ok := strings.Cut(concrete, "/edit?tab="); ok && !formTabs[tab] {
			t.Errorf("%q: %q is not a project Settings tab (projects.js FORM_TABS)", r.Route, tab)
		}
		if got, ok := ResolveRoute(concrete); !ok || got != concrete {
			t.Errorf("ResolveRoute(%q) = %q, %v", concrete, got, ok)
		}
	}
}

func TestResolveRoute(t *testing.T) {
	if got, ok := ResolveRoute(" #/p/12/hooks "); !ok || got != "#/p/12/hooks" {
		t.Errorf("ResolveRoute(#/p/12/hooks) = %q, %v", got, ok)
	}
	if got, ok := ResolveRoute("#/p/3/tasks/40"); !ok || got != "#/p/3/tasks/40" {
		t.Errorf("ResolveRoute(#/p/3/tasks/40) = %q, %v", got, ok)
	}
	for _, bad := range []string{"#/p/x/hooks", "#/nope", "javascript:alert(1)", "#/p/{project}/hooks", "#/p/12/hooks/../x", ""} {
		if got, ok := ResolveRoute(bad); ok {
			t.Errorf("ResolveRoute(%q) accepted as %q", bad, got)
		}
	}
}

func TestSearchHelp(t *testing.T) {
	hits := SearchHelp("claude account", 0)
	if len(hits) == 0 || hits[0].Key != "claude-accounts" {
		t.Fatalf("SearchHelp(claude account) = %+v, want claude-accounts first", hits)
	}
	if len(hits) > 8 {
		t.Errorf("default max is 8, got %d hits", len(hits))
	}
	for _, h := range hits {
		l := strings.ToLower(h.Line)
		if !strings.Contains(l, "claude") || !strings.Contains(l, "account") {
			t.Errorf("hit without every word: %+v", h)
		}
	}
	// diacritics and case are folded
	if a, b := SearchHelp("HÖOKS", 3), SearchHelp("hooks", 3); len(a) == 0 || len(a) != len(b) || a[0] != b[0] {
		t.Errorf("folded search differs: %+v vs %+v", a, b)
	}
	if got := SearchHelp("   ", 5); len(got) != 0 {
		t.Errorf("empty query should return nothing, got %+v", got)
	}
}
