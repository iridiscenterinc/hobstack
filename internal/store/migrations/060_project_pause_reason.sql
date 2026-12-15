-- Why HobStack paused a project on its own (e.g. "Cannot start Carmen: the folder ... does not exist").
-- '' = no reason (the user paused it, or it runs). Cleared by every SetPaused.
ALTER TABLE projects ADD COLUMN pause_reason TEXT NOT NULL DEFAULT '';
