-- Git and Docker status bar.
-- The branch the agent's folder was on when the run started ('' = not a git repo / unknown).
ALTER TABLE runs ADD COLUMN git_branch TEXT NOT NULL DEFAULT '';
-- Saved Docker Compose selections per project folder: which compose files, compose profiles and services start.
CREATE TABLE compose_profiles (
  id INTEGER PRIMARY KEY,
  project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  folder_id INTEGER NOT NULL REFERENCES project_folders(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  files TEXT NOT NULL DEFAULT '[]',
  compose_profiles TEXT NOT NULL DEFAULT '[]',
  services TEXT NOT NULL DEFAULT '[]',
  for_agents INTEGER NOT NULL DEFAULT 1,
  position INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(folder_id, name)
);
-- The folder's active profile (what the bar shows and Start uses); NULL = the unsaved default selection.
ALTER TABLE project_folders ADD COLUMN compose_profile_id INTEGER;
