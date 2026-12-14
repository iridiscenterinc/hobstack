-- Project hooks: rules that run a command or give the agent an instruction when something happens
-- (a Claude Code event or a HobStack board event). event / action / column keys are checked in Go (hooks.go).
CREATE TABLE project_hooks (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  event TEXT NOT NULL,
  matcher TEXT NOT NULL DEFAULT '',
  from_col TEXT NOT NULL DEFAULT '',
  to_col TEXT NOT NULL DEFAULT '',
  col TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  text TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);
CREATE INDEX project_hooks_project ON project_hooks(project_id, position);

-- One row per command execution on a task. hook_id / hook_name are kept as history (no FK: the rule may be deleted).
CREATE TABLE hook_runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  hook_id INTEGER NOT NULL,
  hook_name TEXT NOT NULL,
  event TEXT NOT NULL,
  from_col TEXT NOT NULL DEFAULT '',
  to_col TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  exit_code INTEGER,
  output TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL,
  ended_at TEXT);
CREATE INDEX hook_runs_task ON hook_runs(task_id, id);

-- The name of the rule whose command failed on the task ('' = none); shown on the card.
ALTER TABLE tasks ADD COLUMN hook_failed TEXT NOT NULL DEFAULT '';
