ALTER TABLE spoolman_history ADD COLUMN job TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN spool_id INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_history ADD COLUMN state TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN retried INTEGER NOT NULL DEFAULT 0;
ALTER TABLE spoolman_history ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE spoolman_history ADD COLUMN at_epoch BIGINT NOT NULL DEFAULT -62135596800;
UPDATE spoolman_history SET job=COALESCE(json_extract(body, '$.job'), ''), spool_id=COALESCE(json_extract(body, '$.spool_id'), 0), state=COALESCE(json_extract(body, '$.state'), ''), retried=CASE WHEN COALESCE(json_extract(body,'$.retried'),0)=1 THEN 1 ELSE 0 END, reason=COALESCE(json_extract(body, '$.reason'), ''), at_epoch=COALESCE(unixepoch(json_extract(body,'$.at')), -62135596800);
CREATE INDEX spoolman_booking_match ON spoolman_history(position,job,spool_id,state,retried,reason);
CREATE INDEX spoolman_booking_retention ON spoolman_history(position,at_epoch);
