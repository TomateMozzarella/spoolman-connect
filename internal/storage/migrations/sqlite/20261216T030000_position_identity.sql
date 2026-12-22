ALTER TABLE spoolman_positions ADD COLUMN scope_id TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_positions ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_positions ADD COLUMN tool_id TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX spoolman_position_identity ON spoolman_positions(scope_id,device_id,tool_id) WHERE device_id <> '';
