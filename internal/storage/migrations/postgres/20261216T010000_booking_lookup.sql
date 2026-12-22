ALTER TABLE spoolman_history ADD COLUMN job TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN spool_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_history ADD COLUMN state TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN retried INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_history ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN at_epoch BIGINT NOT NULL DEFAULT -62135596800;
UPDATE spoolman_history SET job=COALESCE((body::jsonb->>'job'), ''), spool_id=COALESCE((body::jsonb->>'spool_id')::bigint, 0), state=COALESCE((body::jsonb->>'state'), ''), retried=CASE WHEN COALESCE((body::jsonb->>'retried')::boolean,false) THEN 1 ELSE 0 END, reason=COALESCE((body::jsonb->>'reason'), ''), at_epoch=COALESCE(FLOOR(EXTRACT(EPOCH FROM (body::jsonb->>'at')::timestamptz))::bigint, -62135596800);
CREATE INDEX spoolman_booking_match ON spoolman_history(position,job,spool_id,state,retried,reason);
CREATE INDEX spoolman_booking_retention ON spoolman_history(position,at_epoch);
