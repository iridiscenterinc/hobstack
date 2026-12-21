-- A Claude account that hit its usage limit (5-hour, session or weekly): until when HobStack treats it as used up.
-- '' = not limited. Set when a run fails with the limit, cleared once the time passed.
ALTER TABLE account_usage ADD COLUMN limited_until TEXT NOT NULL DEFAULT '';
-- A project paused by HobStack because its account hit the limit: it starts again by itself when the account resets.
ALTER TABLE projects ADD COLUMN limit_wait INTEGER NOT NULL DEFAULT 0;
-- A project moved to another account while its own was used up: the account to go back to (0 = Default) when it
-- resets. NULL = not moved.
ALTER TABLE projects ADD COLUMN home_account INTEGER;
