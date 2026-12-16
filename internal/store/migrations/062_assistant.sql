-- The global assistant: its chat (one thread, not tied to a project) and its single state row.
CREATE TABLE assistant_messages (
    id         INTEGER PRIMARY KEY,
    role       TEXT NOT NULL,
    text       TEXT NOT NULL,
    page       TEXT NOT NULL DEFAULT '',
    run_id     TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);
CREATE TABLE assistant_state (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    session_id      TEXT NOT NULL DEFAULT '',
    system_hash     TEXT NOT NULL DEFAULT '',
    chat_from       INTEGER NOT NULL DEFAULT 0,
    spend_month     TEXT NOT NULL DEFAULT '',
    spend_month_usd REAL NOT NULL DEFAULT 0,
    spend_total_usd REAL NOT NULL DEFAULT 0
);
INSERT INTO assistant_state(id) VALUES (1);
