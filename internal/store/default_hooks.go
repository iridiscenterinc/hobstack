package store

import "database/sql"

// The hooks every new project starts with (off, created by the user: created_by NULL; only with Store.DefaultHooks on). They are ordinary rules:
// the user can edit, turn off or delete them in the project's Hooks tab. Existing projects are not touched.

// DefaultHooks returns the rules a new project gets (the project id is filled in by addDefaultHooks).
func DefaultHooks() []Hook {
	return []Hook{{
		Name:    "Document new endpoints on Done",
		Event:   HookEnteredColumn,
		Column:  "done",
		Action:  HookActionInstruction,
		Text:    endpointDocsText,
		Enabled: false, // off: the user turns it on per project in the Hooks tab
	}}
}

// endpointDocsText: framework-agnostic; an agent in a project with no HTTP endpoints does nothing.
const endpointDocsText = `The task has entered Done. Check whether this task's changes added or changed HTTP endpoints: read the task's diff and the project's routing code (route files, router setup, controller or handler annotations / decorators, route groups and prefixes). If it added or changed no endpoint (or the project is not an HTTP service), do nothing.

For each new or changed endpoint, write or update a file in the documentation/ directory at the root of your folder:
- The file name is the full route path with every prefix: slashes become "-", path parameters stay in braces, then .md. Example: /api/v1/users/{id}/permissions -> documentation/api-v1-users-{id}-permissions.md.
- One file per path. Each method (GET, PUT, ...) gets its own section in the same file. If the file exists, update it; do not overwrite it blindly.

Content, in English, for each method:
1. Title: METHOD /full/path.
2. What it does: 1-3 sentences.
3. How it works: the real flow, read from the code: middleware, authentication and the permission it requires, request validation, the handler / service / repository it calls, what it reads from or writes to storage. Name the classes or functions and their files.
4. Parameters: a table with name, location (path / query / header / body), type, whether it is required, and the validation rules, taken exactly from the code.
5. Responses: a success example in the project's real response shape, plus the possible errors (for example 400, 401, 403, 404, 422) with an example each.
6. curl examples: one success and one or two errors, using the variables $BASE_URL and $TOKEN (the auth header the project expects, and Accept: application/json). Never real tokens, emails or data.

Write everything with Edit / Write. Do not commit. At the end, say which files you wrote in documentation/.`

// addDefaultHooks adds DefaultHooks to a just-created project, inside its creation transaction
// (CreateProject / CreateProjectWithTeam), when s.DefaultHooks is on.
func (s *Store) addDefaultHooks(tx *sql.Tx, projectID int64) error {
	if !s.DefaultHooks {
		return nil
	}
	ts := now()
	for i, h := range DefaultHooks() {
		if _, err := tx.Exec(`INSERT INTO project_hooks (project_id, name, event, matcher, from_col, to_col, col, action, text, enabled, position, created_by, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?)`,
			projectID, h.Name, h.Event, h.Matcher, h.FromCol, h.ToCol, h.Column, h.Action, h.Text, h.Enabled, i+1, ts, ts); err != nil {
			return err
		}
	}
	return nil
}
