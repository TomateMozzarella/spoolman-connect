ALTER TABLE spoolman_positions ADD COLUMN spool_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_positions ADD COLUMN pending_spool_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_positions ADD COLUMN pending_mm DOUBLE PRECISION NOT NULL DEFAULT 0;
UPDATE spoolman_positions SET spool_id=COALESCE((body::jsonb->>'spool_id')::integer, 0), pending_spool_id=COALESCE((body::jsonb->>'pending_spool_id')::integer, 0), pending_mm=COALESCE((body::jsonb->>'pending_mm')::double precision, 0);
CREATE INDEX spoolman_loaded_spool ON spoolman_positions(spool_id);
CREATE INDEX spoolman_pending_spool ON spoolman_positions(pending_spool_id) WHERE pending_mm > 0;
ALTER TABLE spoolman_history RENAME COLUMN ordinal TO id;
CREATE TABLE spoolman_profiles (
  scope TEXT NOT NULL,
  spool_id INTEGER NOT NULL,
  grams_per_mm DOUBLE PRECISION NOT NULL,
  material TEXT NOT NULL,
  color TEXT NOT NULL,
  PRIMARY KEY(scope, spool_id)
);
