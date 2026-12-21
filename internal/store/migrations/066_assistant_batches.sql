-- The assistant's changes (Kai, phase 2): each tool call that changes something is one batch, Proposed (waiting for
-- the user's Apply / Drop) or applied directly by the mode; an applied batch can be undone while nothing changed it.
-- ops: JSON of the operations (with the values before / after once applied); changes: JSON of the card's lines.
CREATE TABLE assistant_batches (
  id         INTEGER PRIMARY KEY,
  created_at TEXT NOT NULL,
  status     TEXT NOT NULL CHECK (status IN ('proposed', 'applied', 'dropped', 'undone', 'failed')),
  tool       TEXT NOT NULL,
  project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
  title      TEXT NOT NULL DEFAULT '',
  ops        TEXT NOT NULL DEFAULT '[]',
  changes    TEXT NOT NULL DEFAULT '[]',
  note       TEXT NOT NULL DEFAULT '',
  error      TEXT NOT NULL DEFAULT '',
  decided_at TEXT
);
-- the chat row that shows a batch's card (role "batch"); 0 = none
ALTER TABLE assistant_messages ADD COLUMN batch_id INTEGER NOT NULL DEFAULT 0;
