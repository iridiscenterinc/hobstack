package assistant

// help.go: the user guide the assistant reads (help/*.md) and the route map it uses to open pages (help/routes.json).
// Both are embedded in the binary. help_test.go checks every route against the router in static/js/app.js.

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"
)

//go:embed help/*.md help/routes.json
var helpFS embed.FS

// HelpTopic is one page of the guide. Key = the file name without .md.
type HelpTopic struct{ Key, Title, Summary string }

// HelpHit is one line of a page that contains every word of a search.
type HelpHit struct{ Key, Title, Line string }

// Route is one entry of the route map: a hash route (with {project}, {task}, {item}, {agent}, {topic} placeholders), the page's
// name and what the user finds there.
type Route struct {
	Route string `json:"route"`
	Page  string `json:"page"`
	What  string `json:"what"`
}

// loaded once: the pages never change while the app runs
var (
	helpOnce   sync.Once
	helpTopics []HelpTopic
	helpText   map[string]string
	helpRoutes []Route
	routeREs   []*regexp.Regexp // one per helpRoutes entry, placeholders as digits
)

func loadHelp() {
	helpOnce.Do(func() {
		helpText = map[string]string{}
		names, _ := fs.Glob(helpFS, "help/*.md")
		for _, name := range names {
			data, err := helpFS.ReadFile(name)
			if err != nil {
				continue
			}
			key := strings.TrimSuffix(strings.TrimPrefix(name, "help/"), ".md")
			text := string(data)
			helpText[key] = text
			title, summary := titleAndSummary(text)
			helpTopics = append(helpTopics, HelpTopic{Key: key, Title: title, Summary: summary})
		}
		sort.Slice(helpTopics, func(i, j int) bool { return helpTopics[i].Key < helpTopics[j].Key })

		data, err := helpFS.ReadFile("help/routes.json")
		if err == nil {
			_ = json.Unmarshal(data, &helpRoutes) // a broken file = no routes; the tests catch it
		}
		for _, r := range helpRoutes {
			pattern := regexp.QuoteMeta(r.Route)
			for _, p := range []string{"project", "task", "item", "agent", "topic"} {
				pattern = strings.ReplaceAll(pattern, regexp.QuoteMeta("{"+p+"}"), "[0-9]+")
			}
			routeREs = append(routeREs, regexp.MustCompile("^"+pattern+"$"))
		}
	})
}

// titleAndSummary: the "# Title" line and the first non-empty line after it.
func titleAndSummary(text string) (string, string) {
	lines := strings.Split(text, "\n")
	title := strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
	for _, l := range lines[1:] {
		if s := strings.TrimSpace(l); s != "" {
			return title, s
		}
	}
	return title, ""
}

// HelpTopics lists the guide's pages, sorted by key.
func HelpTopics() []HelpTopic {
	loadHelp()
	return append([]HelpTopic(nil), helpTopics...)
}

// ReadHelp returns one page of the guide; an unknown key is an error that lists the known ones.
func ReadHelp(key string) (string, error) {
	loadHelp()
	key = strings.TrimSuffix(strings.TrimSpace(key), ".md")
	if text, ok := helpText[key]; ok {
		return text, nil
	}
	keys := make([]string, 0, len(helpTopics))
	for _, t := range helpTopics {
		keys = append(keys, t.Key)
	}
	return "", fmt.Errorf("unknown help topic %q; topics: %s", key, strings.Join(keys, ", "))
}

// foldMap: the common diacritics (Romanian and Latin) -> base letter, as in the store's memory search.
var foldMap = strings.NewReplacer(
	"ă", "a", "â", "a", "á", "a", "à", "a", "ä", "a", "ã", "a", "å", "a",
	"î", "i", "í", "i", "ì", "i", "ï", "i",
	"ș", "s", "ş", "s", "ț", "t", "ţ", "t",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ñ", "n", "ç", "c",
)

func fold(s string) string { return foldMap.Replace(strings.ToLower(s)) }

// SearchHelp returns the lines of the guide that contain every word of query (case and diacritics folded), best first:
// a line scores one point per occurrence of a word, plus two per word found in its page's title. max <= 0 means 8.
func SearchHelp(query string, max int) []HelpHit {
	loadHelp()
	if max <= 0 {
		max = 8
	}
	words := strings.Fields(fold(query))
	if len(words) == 0 {
		return nil
	}
	type scored struct {
		hit   HelpHit
		score int
		order int
	}
	var all []scored
	for _, t := range helpTopics {
		title := fold(t.Title)
		bonus := 0
		for _, w := range words {
			if strings.Contains(title, w) {
				bonus += 2
			}
		}
		for i, line := range strings.Split(helpText[t.Key], "\n") {
			if i == 0 { // the title line: counted through the bonus instead
				continue
			}
			l := fold(line)
			score := 0
			for _, w := range words {
				n := strings.Count(l, w)
				if n == 0 {
					score = -1
					break
				}
				score += n
			}
			if score < 0 {
				continue
			}
			all = append(all, scored{HelpHit{Key: t.Key, Title: t.Title, Line: strings.TrimSpace(line)}, score + bonus, len(all)})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].score > all[j].score })
	if len(all) > max {
		all = all[:max]
	}
	out := make([]HelpHit, len(all))
	for i, s := range all {
		out[i] = s.hit
	}
	return out
}

// Routes returns the route map.
func Routes() []Route {
	loadHelp()
	return append([]Route(nil), helpRoutes...)
}

// ResolveRoute accepts a concrete route ("#/p/12/hooks") when it matches an entry of the route map, with numbers in
// place of the placeholders. It returns the route trimmed of spaces.
func ResolveRoute(route string) (string, bool) {
	loadHelp()
	route = strings.TrimSpace(route)
	if !strings.HasPrefix(route, "#/") || len(route) > 200 {
		return "", false
	}
	for _, re := range routeREs {
		if re.MatchString(route) {
			return route, true
		}
	}
	return "", false
}
