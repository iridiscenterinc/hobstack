-- An agent says a task cannot go on without a command that is on Block (MCP tool need_command):
-- the agent's reason on the access request (kind 'blocked'), and a grant that lifts the Block for one task.
ALTER TABLE access_requests ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE command_grants ADD COLUMN unblock INTEGER NOT NULL DEFAULT 0;
