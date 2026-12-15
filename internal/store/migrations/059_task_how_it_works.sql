-- "How it works" on a task: the flow in plain words and the main code parts (report_done how_it_works).
-- how_parts is a JSON list of {name, file, role}; '' = none.
ALTER TABLE tasks ADD COLUMN how_flow TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN how_parts TEXT NOT NULL DEFAULT '';
