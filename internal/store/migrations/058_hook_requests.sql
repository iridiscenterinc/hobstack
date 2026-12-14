-- An agent's proposed command hook (create_hook / update_hook): it is not active until the user approves it in Needs you.
-- hook_id NULL = a new rule; otherwise the rule it changes. The rule fields are what the rule becomes on approval.
CREATE TABLE hook_requests (
  id          INTEGER PRIMARY KEY,
  project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  agent_id    INTEGER NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
  hook_id     INTEGER,
  hook_updated_at TEXT,         -- the rule's updated_at when the agent asked: approving a stale request is refused
  name        TEXT NOT NULL,
  event       TEXT NOT NULL,
  matcher     TEXT NOT NULL DEFAULT '',
  from_col    TEXT NOT NULL DEFAULT '',
  to_col      TEXT NOT NULL DEFAULT '',
  col         TEXT NOT NULL DEFAULT '',
  action      TEXT NOT NULL,
  text        TEXT NOT NULL,
  enabled     INTEGER NOT NULL DEFAULT 1,
  status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'approved', 'declined')),
  created_at  TEXT NOT NULL,
  decided_at  TEXT
);
CREATE INDEX hook_requests_project ON hook_requests(project_id, status);
