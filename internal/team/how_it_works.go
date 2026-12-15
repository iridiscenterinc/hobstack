package team

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"hobstack/internal/store"
)

// How it works on tasks: report_done's how_it_works (store.HowItWorks) is required when the run changed code,
// and the subtasks' ones reach the lead (the review note, the subtask list in its turn) so it can compose its own.

// notCodeExt: the files whose change does not need a how_it_works: docs, plain text, data / config, images, PDFs.
// Anything else (source, templates, styles, scripts, files without an extension such as Makefile) counts as code.
var notCodeExt = map[string]bool{
	".md": true, ".markdown": true, ".mdx": true, ".txt": true, ".rst": true, ".adoc": true, ".org": true, ".log": true,
	".csv": true, ".tsv": true, ".json": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".lock": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".avif": true, ".bmp": true, ".ico": true,
	".svg": true, ".pdf": true,
}

// isCodeFile: the path is a code file (see notCodeExt).
func isCodeFile(path string) bool {
	return !notCodeExt[strings.ToLower(filepath.Ext(path))]
}

// changeReporter: the runner that knows which files a run has modified so far (runner.Manager).
type changeReporter interface {
	ChangedFiles(runID string) ([]string, bool)
}

// codeChanged: the code files the run modified so far with Edit / Write; nil when none or unknown (no run id,
// a runner that does not know the run): then how_it_works is not required.
func (t *Team) codeChanged(runID string) []string {
	if runID == "" {
		return nil
	}
	cr, ok := t.runs.(changeReporter)
	if !ok {
		return nil
	}
	files, known := cr.ChangedFiles(runID)
	if !known {
		return nil
	}
	var out []string
	for _, f := range files {
		if isCodeFile(f) {
			out = append(out, f)
		}
	}
	return out
}

// missingHowError: report_done's answer when the run changed code and how_it_works is missing.
func missingHowError(code []string) error {
	names := make([]string, 0, 3)
	for _, f := range code {
		if len(names) == 3 {
			names = append(names, fmt.Sprintf("+%d more", len(code)-3))
			break
		}
		names = append(names, filepath.Base(f))
	}
	return errors.New("this run changed code (" + strings.Join(names, ", ") + "): add how_it_works to report_done. " +
		"flow = 2-5 plain sentences on how the logic works end to end; parts = the main classes / methods / functions " +
		"in the flow, each with its file (relative to your folder) and its role in one line. Short, for a developer who did not read the code.")
}

// howBlock: a task's how_it_works as compact text ("How it works: <flow>" then "- name (file): role"), each line
// prefixed with indent; "" when the task has none.
func howBlock(task store.Task, indent string) string {
	h := task.HowItWorks
	if h == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(indent + "How it works: " + strings.Join(strings.Fields(h.Flow), " "))
	for _, p := range h.Parts {
		b.WriteString("\n" + indent + "- " + p.Name)
		if p.File != "" {
			b.WriteString(" (" + p.File + ")")
		}
		b.WriteString(": " + p.Role)
	}
	return b.String()
}

// howSuffix: howBlock after a blank line, for the review notes; "" when the task has none.
func howSuffix(task store.Task) string {
	if h := howBlock(task, ""); h != "" {
		return "\n\n" + h
	}
	return ""
}

// missingHowTreeError: a root reports a task whose work (its own or its subtasks') changed code without how_it_works.
func missingHowTreeError(task store.Task, code []string) error {
	return errors.New(strings.Replace(missingHowError(code).Error(), "this run changed code",
		"the work on "+task.Ref()+" (with its subtasks) changed code", 1) +
		" Compose it from your subtasks' how it works: one flow for the whole change and its main parts.")
}
