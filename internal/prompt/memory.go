package prompt

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"hobstack/internal/store"
)

// Limits of the index in the turn (spec: the project memory).
const (
	memoryIndexMax   = 40
	memoryIndexChars = 3000
	memoryMoreRoom   = 60 // room kept for the "... N more" row
)

// howMemory: the rule for all agents; the index comes in the turn, not here (the system prompt does not change with the memory).
const howMemory = `Project memory holds decisions and facts that every agent of this project must follow; it is listed in your turn. ` +
	`Follow it. Save to it with mcp__team__remember only what outlives this task: a general rule behind a send-back or a ` +
	`rejection, a decision the user made (in chat, when unblocking, in Decide), an architecture or convention choice. Use a ` +
	`short stable key (area.topic) and update the existing key instead of adding a near duplicate. Do not save task ` +
	`progress, file lists or anything already in the project's shared context. If an entry is wrong or outdated, update or ` +
	`forget it and say why. Give temporary facts (the state of a branch, work in progress, a temporary workaround) expires_in_days; ` +
	`keep rules and decisions permanent.`

// howCodeNotes: the rule for code notes (how the code works), next to howMemory in the system prompt.
const howCodeNotes = `Code notes in the memory (kind "code") explain how parts of the code work. Before exploring an area to understand ` +
	`how it works, search the memory first (mcp__team__search_memory, by words or a file path); if a note answers it and is not ` +
	`marked possibly stale, rely on it (read its full text with mcp__team__recall) instead of re-reading the code. After you had to explore to understand something one Read ` +
	`would not tell (a flow across modules, where a value really comes from, a trap, why it is done this way), save a code note ` +
	`with mcp__team__remember: kind "code", the files or folders it covers in paths, the answer in the summary, the flow and the ` +
	`key files in the text; one note per flow or area, updating the existing one. Do not save descriptions of single functions, ` +
	`file lists or task progress. If you rely on a note marked possibly stale, check it, then save it again unchanged (confirms it) ` +
	`or fix it; if you changed files a note covers and it is now wrong, update it in the same task. Code notes are permanent.`

// Limits of the code notes lines in the turn.
const (
	codeAreasChars = 300
	codeHintsMax   = 5
	moreAreasRoom  = 20 // room kept for "+N more areas"
)

// LessonsPrefix: the prefix of an agent's lessons keys (from feedback): "lessons.<normalized name, max 20>.".
func LessonsPrefix(agentName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(agentName) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	seg := b.String()
	if len(seg) > 20 {
		seg = seg[:20]
	}
	seg = strings.TrimRight(seg, ".-")
	if seg == "" {
		seg = "agent"
	}
	return "lessons." + seg + "."
}

// ownLessonsFirst: locked, then the keys with the agent's prefix, then the rest, each group in the order received.
// agentName empty = the order received.
func ownLessonsFirst(entries []store.Memory, agentName string) []store.Memory {
	if agentName == "" {
		return entries
	}
	prefix := LessonsPrefix(agentName)
	var locked, own, rest []store.Memory
	for _, m := range entries {
		switch {
		case m.Locked:
			locked = append(locked, m)
		case strings.HasPrefix(m.Key, prefix):
			own = append(own, m)
		default:
			rest = append(rest, m)
		}
	}
	return append(append(locked, own...), rest...)
}

// MemoryIndex: the "Project memory" block in the turn, in the order received (store.ListMemory: locked, then recent),
// with the agent's lessons (LessonsPrefix) right after the locked ones.
// withTools = false for runs without the memory tools (brainstorming). Empty = "".
func MemoryIndex(entries []store.Memory, withTools bool, agentName string) string {
	entries = rulesOnly(entries)
	if len(entries) == 0 {
		return ""
	}
	entries = ownLessonsFirst(entries, agentName)
	head, lines := memoryIndexLines(entries, withTools)
	var b strings.Builder
	b.WriteString(head)
	for _, l := range lines {
		b.WriteString(l)
	}
	if rest := len(entries) - len(lines); rest > 0 {
		fmt.Fprintf(&b, "\n- ... %d more", rest)
		if withTools {
			b.WriteString(": search with mcp__team__search_memory")
		}
	}
	return b.String()
}

// MemoryIndexShown: how many entries (the first ones, in the order received) go into the index in the turn of a run with tools.
// The Memory tab marks the others (agents find them only by searching).
func MemoryIndexShown(entries []store.Memory) int {
	_, lines := memoryIndexLines(rulesOnly(entries), true)
	return len(lines)
}

// memoryIndexLines: the title and the rows that fit the limits (40 rows, 3000 characters with room for "N more").
func memoryIndexLines(entries []store.Memory, withTools bool) (string, []string) {
	head := "Project memory (decisions and facts saved by the team):"
	if withTools {
		head = "Project memory (decisions and facts saved by the team; read the full text with mcp__team__recall):"
	}
	size := len([]rune(head))
	var lines []string
	for _, m := range entries {
		if len(lines) == memoryIndexMax {
			break
		}
		meta := m.AuthorName
		if m.Locked {
			meta = "locked, " + meta
		}
		if m.TaskRef != "" {
			meta += ", " + m.TaskRef
		}
		line := fmt.Sprintf("\n- %s: %s (%s)", m.Key, m.Summary, meta)
		n := len([]rune(line))
		if size+n > memoryIndexChars-memoryMoreRoom {
			break
		}
		lines = append(lines, line)
		size += n
	}
	return head, lines
}

// rulesOnly drops the code notes: the rules index lists only rules (a list with no code notes comes back as it is).
func rulesOnly(entries []store.Memory) []store.Memory {
	out := make([]store.Memory, 0, len(entries))
	for _, m := range entries {
		if m.Kind != store.MemoryKindCode {
			out = append(out, m)
		}
	}
	if len(out) == len(entries) {
		return entries
	}
	return out
}

// CodeNoteAreas: one line naming the areas (the key part before the first ".") of the code notes, most notes first.
// "" when there are no code notes.
func CodeNoteAreas(notes []store.Memory) string {
	counts := map[string]int{}
	for _, m := range notes {
		if m.Kind != store.MemoryKindCode {
			continue
		}
		area, _, _ := strings.Cut(m.Key, ".")
		counts[area]++
	}
	if len(counts) == 0 {
		return ""
	}
	areas := make([]string, 0, len(counts))
	for a := range counts {
		areas = append(areas, a)
	}
	sort.Slice(areas, func(i, j int) bool {
		if counts[areas[i]] != counts[areas[j]] {
			return counts[areas[i]] > counts[areas[j]]
		}
		return areas[i] < areas[j]
	})
	head := "Code notes (how the code works; search with mcp__team__search_memory, by words or a file path): "
	size := len([]rune(head))
	var parts []string
	for i, a := range areas {
		part := fmt.Sprintf("%s (%d)", a, counts[a])
		// Cut before the limit, leaving room for the "+N more areas" part.
		if i > 0 && size+len([]rune(part)) > codeAreasChars-moreAreasRoom {
			parts = append(parts, fmt.Sprintf("+%d more areas", len(areas)-i))
			break
		}
		parts = append(parts, part)
		size += len([]rune(part)) + 2
	}
	return head + strings.Join(parts, ", ")
}

// stopWords: common English words that say nothing about the code (4+ letters, the shorter ones are never matched).
var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`this that with from should when make into have been will would could their there about which ` +
		`while where what then than them they your more most some such also only just like each other need needs does done ` +
		`using used uses after before over under again because being both same very ` +
		`task tasks code file files`) {
		stopWords[w] = true
	}
}

// words: the folded words of 4 or more letters or digits of s, without the stop words.
func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(store.FoldText(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 4 && !stopWords[w] {
			out[w] = true
		}
	}
	return out
}

// CodeNotesForTask: the code notes that may help with a task, as "key: summary" lines (no bodies). touched = the files
// changed by the task, its parent and its thread; stale = the ids of the notes that may be out of date. "" when nothing qualifies.
func CodeNotesForTask(notes []store.Memory, stale map[int64]bool, touched []store.NotePath, title, description string) string {
	taskWords := words(title + " " + description)
	type scored struct {
		m     store.Memory
		score int
	}
	var hits []scored
	for _, m := range notes {
		if m.Kind != store.MemoryKindCode {
			continue
		}
		covered := 0
		for _, f := range touched {
			for _, p := range m.Paths {
				if store.NoteCovers(p, f) {
					covered++
					break
				}
			}
		}
		text := m.Key + " " + m.Summary
		for _, p := range m.Paths {
			text += " " + p.Path
		}
		noteWords := words(text)
		matched := 0
		for w := range taskWords {
			if noteWords[w] {
				matched++
			}
		}
		if covered == 0 && matched < 2 {
			continue
		}
		hits = append(hits, scored{m, covered*10 + matched})
	}
	if len(hits) == 0 {
		return ""
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].m.UpdatedAt.After(hits[j].m.UpdatedAt)
	})
	if len(hits) > codeHintsMax {
		hits = hits[:codeHintsMax]
	}
	var b strings.Builder
	b.WriteString("Code notes that may help with this task (read with mcp__team__recall):")
	for _, h := range hits {
		fmt.Fprintf(&b, "\n- %s: %s", h.m.Key, h.m.Summary)
		if stale[h.m.ID] {
			b.WriteString(" (possibly stale)")
		}
	}
	return b.String()
}
