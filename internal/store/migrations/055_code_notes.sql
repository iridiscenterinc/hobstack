-- Code notes: project memory entries tied to files (kind 'code'), with the paths as JSON ('' = none)
-- and the last time someone confirmed them. Every existing entry is a rule.
ALTER TABLE project_memory ADD COLUMN kind TEXT NOT NULL DEFAULT 'rule';
ALTER TABLE project_memory ADD COLUMN paths TEXT NOT NULL DEFAULT '';
ALTER TABLE project_memory ADD COLUMN confirmed_at TEXT;
ALTER TABLE project_memory_versions ADD COLUMN paths TEXT NOT NULL DEFAULT '';

-- State of the last "init code notes" run of a project.
CREATE TABLE project_memory_runs (
  project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
  ran_at TEXT, model TEXT NOT NULL DEFAULT '', cost_usd REAL NOT NULL DEFAULT 0,
  added INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL DEFAULT 0, forgotten INTEGER NOT NULL DEFAULT 0,
  last_error TEXT NOT NULL DEFAULT '');
