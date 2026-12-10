-- The task summary read by the user at the top of the task modal (filled by create_task / start_task / report_done).
ALTER TABLE tasks ADD COLUMN goal TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN done_when TEXT NOT NULL DEFAULT '[]';
ALTER TABLE tasks ADD COLUMN outcome TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN verified TEXT NOT NULL DEFAULT '[]';
ALTER TABLE tasks ADD COLUMN not_done TEXT NOT NULL DEFAULT '[]';
ALTER TABLE tasks ADD COLUMN done_met TEXT NOT NULL DEFAULT '[]';
