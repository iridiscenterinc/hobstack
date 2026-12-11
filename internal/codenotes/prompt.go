package codenotes

import (
	"fmt"
	"strings"

	"hobstack/internal/store"
)

const systemPrompt = `You write the code notes of a software project: short explanations of how its code works, saved in the ` +
	`project memory so the team's agents do not have to explore the same code again. You only read: do not change any file. Rules:
- Read before you write: README, CLAUDE.md, entry points, the main packages, routes, queues, database code. A note says only ` +
	`what the code shows; never invent parts or connections.
- One note per flow or area (a request flow across modules, where a value really comes from, how a job is scheduled, a trap, ` +
	`why something is done in an unobvious way). Not one note per function or file, and no file lists or task progress.
- Cover the whole project, not only its main flow: every code area in the list gets at least one note whose paths are ` +
	`inside that area (a note on a parent folder does not cover it). A big area (over 60 code files) gets one note per main ` +
	`flow in it. Skip an area only after reading it, when it holds nothing worth explaining (plain models, DTOs, config).
- Do not stop while an area is still not covered. Work through the list from the biggest uncovered areas; if the run is ` +
	`stopped, the notes you saved stay and the next run continues from what is left.
- Save each note with mcp__team__remember: kind code, a key like area.topic (for example checkout.payment-flow), the files or ` +
	`folders it covers in paths, the answer in the summary (one line, at most 140 characters) and the flow and the key files in the ` +
	`text (at most 4000 characters).
- Search the memory first (mcp__team__search_memory). If a note for the area exists, update it with the same key; do not ` +
	`add a near duplicate.
- A note that is still right after you checked the code: save it again unchanged (this confirms it). A note that no longer ` +
	`matches the code: fix it with the same key, or delete it with mcp__team__forget and the reason.
- Never touch rules (entries that are not code notes) or notes locked by the user; the tools refuse them.
- If a tool returns an error, fix the call and try again.`

// turnPrompt: the project, its folders, the existing code notes (with staleness) and the task.
func turnPrompt(in Input, notes []store.Memory, stale map[int64]store.NoteStaleness) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Project: %s\n", in.Name)
	if g := strings.TrimSpace(in.Goal); g != "" {
		fmt.Fprintf(&b, "Goal: %s\n", g)
	}
	b.WriteString("\nFolders you can read:\n")
	for _, f := range in.Folders {
		fmt.Fprintf(&b, "- %s: %s\n", f.Name, f.Path)
	}
	if len(in.Folders) > 1 {
		b.WriteString("\nAlways write paths as <folder name>/<path>, for example " + in.Folders[0].Name + "/src/main.go.\n")
	}

	var code []store.Memory
	for _, m := range notes {
		if m.Kind == store.MemoryKindCode && m.DeletedAt == nil {
			code = append(code, m)
		}
	}
	if len(code) == 0 {
		b.WriteString("\nThe project has no code notes yet.\n")
	} else {
		b.WriteString("\nCode notes that already exist:\n")
		for _, m := range code {
			labels := make([]string, len(m.Paths))
			for i, p := range m.Paths {
				labels[i] = store.NotePathLabel(in.Folders, p)
			}
			fmt.Fprintf(&b, "- %s: %s [%s]", m.Key, m.Summary, strings.Join(labels, ", "))
			if st := stale[m.ID]; st.Stale() {
				var why []string
				if len(st.Tasks) > 0 {
					why = append(why, strings.Join(st.Tasks, ", "))
				}
				for _, p := range st.Missing {
					why = append(why, "missing "+store.NotePathLabel(in.Folders, p))
				}
				fmt.Fprintf(&b, " (possibly stale: %s)", strings.Join(why, "; "))
			}
			if m.Locked {
				b.WriteString(" (locked by the user: do not change)")
			}
			b.WriteString("\n")
		}
	}

	if areas := Areas(in.Folders, in.Files, notes); len(areas) > 0 {
		covered := 0
		for _, a := range areas {
			if len(a.Notes) > 0 {
				covered++
			}
		}
		fmt.Fprintf(&b, "\nCode areas (%d of %d areas covered):\n", covered, len(areas))
		for _, a := range areas {
			state := "not covered"
			if len(a.Notes) > 0 {
				state = strings.Join(a.Notes, ", ")
			}
			fmt.Fprintf(&b, "- %s (%d code files): %s\n", a.Label, a.Files, state)
		}
	}

	b.WriteString("\nTask: map this project's code into notes, so that every area in the list is covered, one note per flow or " +
		"area, following the rules above. At the end, list in your last message the areas you skipped on purpose and why. Check the notes marked possibly stale first: update the ones that changed (same key), " +
		"confirm the ones that are still right, and forget the ones that no longer match the code. Do not duplicate an existing " +
		"key, and do not touch notes that are locked or that are not code notes. Use recall to read a note's full text.\n")
	return b.String()
}
