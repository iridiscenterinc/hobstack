-- Brainstorm as a debate: answers in fragments, reaction rounds, a moderator, a verdict.
ALTER TABLE brainstorm_topics ADD COLUMN auto_rounds INTEGER NOT NULL DEFAULT 3;
ALTER TABLE brainstorm_topics ADD COLUMN status TEXT NOT NULL DEFAULT 'open';   -- open | decided
ALTER TABLE brainstorm_topics ADD COLUMN decided_at TEXT;

ALTER TABLE brainstorm_rounds ADD COLUMN kind TEXT NOT NULL DEFAULT 'ask';      -- ask | react
ALTER TABLE brainstorm_rounds ADD COLUMN auto INTEGER NOT NULL DEFAULT 0;       -- part of the automatic sequence
ALTER TABLE brainstorm_rounds ADD COLUMN selection INTEGER NOT NULL DEFAULT 0;  -- work only on the selection

-- new card kinds: answer | reaction | verdict | signoff (old idea / wild / question / combined stay)
ALTER TABLE brainstorm_cards ADD COLUMN verdict_id INTEGER;                     -- verdict / sign-off cards
ALTER TABLE brainstorm_cards ADD COLUMN superseded INTEGER NOT NULL DEFAULT 0;  -- replaced by Another answer
ALTER TABLE brainstorm_cards ADD COLUMN stance TEXT NOT NULL DEFAULT '';        -- answer: short stance; signoff: agree | reserve
ALTER TABLE brainstorm_cards ADD COLUMN summary TEXT NOT NULL DEFAULT '';
ALTER TABLE brainstorm_cards ADD COLUMN data TEXT NOT NULL DEFAULT '{}';        -- JSON per kind (reaction items, signoff note / task)

CREATE TABLE brainstorm_fragments (
  id       INTEGER PRIMARY KEY,
  card_id  INTEGER NOT NULL REFERENCES brainstorm_cards(id) ON DELETE CASCADE,
  pos      INTEGER NOT NULL,
  label    TEXT NOT NULL DEFAULT '',
  text     TEXT NOT NULL DEFAULT '',
  selected INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX brainstorm_fragments_card ON brainstorm_fragments(card_id);

CREATE TABLE brainstorm_moderations (
  id         INTEGER PRIMARY KEY,
  topic_id   INTEGER NOT NULL REFERENCES brainstorm_topics(id) ON DELETE CASCADE,
  round_id   INTEGER NOT NULL REFERENCES brainstorm_rounds(id) ON DELETE CASCADE,
  status     TEXT NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting', 'running', 'done', 'failed')),
  headline   TEXT NOT NULL DEFAULT '',
  points     TEXT NOT NULL DEFAULT '[]',   -- JSON [{text, kind, agents}]
  dispute    TEXT,                         -- JSON {question, options:[{agent, title, text}]} or NULL
  prompts    TEXT NOT NULL DEFAULT '[]',   -- JSON []string
  choice     INTEGER,                      -- chosen option index, NULL = none
  stale      INTEGER NOT NULL DEFAULT 0,
  run_id     TEXT NOT NULL DEFAULT '',
  error      TEXT NOT NULL DEFAULT '',
  cost_usd   REAL NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX brainstorm_moderations_topic ON brainstorm_moderations(topic_id);
CREATE INDEX brainstorm_moderations_round ON brainstorm_moderations(round_id);

CREATE TABLE brainstorm_verdicts (
  id          INTEGER PRIMARY KEY,
  topic_id    INTEGER NOT NULL REFERENCES brainstorm_topics(id) ON DELETE CASCADE,
  author_id   INTEGER NOT NULL,            -- the agent that wrote it (no FK: history)
  card_id     INTEGER NOT NULL,            -- the verdict card (status, run, error live there)
  headline    TEXT NOT NULL DEFAULT '',
  decisions   TEXT NOT NULL DEFAULT '[]',  -- JSON [{text, sources}]
  excluded    TEXT NOT NULL DEFAULT '[]',  -- JSON [{agent, text, why}]
  tasks       TEXT NOT NULL DEFAULT '[]',  -- JSON [{key, owner, title, description, off}]
  edited      INTEGER NOT NULL DEFAULT 0,
  edited_at   TEXT,
  accepted_at TEXT,
  task_ids    TEXT NOT NULL DEFAULT '[]',  -- JSON []int64, the tasks created at accept
  created_at  TEXT NOT NULL
);
CREATE INDEX brainstorm_verdicts_topic ON brainstorm_verdicts(topic_id);
