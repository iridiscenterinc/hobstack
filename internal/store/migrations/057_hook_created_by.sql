-- The agent that made a hook through its MCP tools (NULL = the user, from the Hooks tab).
-- No FK: a deleted agent stays only as an id the UI no longer resolves.
ALTER TABLE project_hooks ADD COLUMN created_by INTEGER;
