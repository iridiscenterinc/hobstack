-- The assistant's context at the end of its last run (input + cache tokens), shown in the panel and checked against
-- the limit in Settings → Assistant; 0 = unknown or a fresh session.
ALTER TABLE assistant_state ADD COLUMN context_tokens INTEGER NOT NULL DEFAULT 0;
