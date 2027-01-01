-- Section zero retains older aggregates and usage outside a print.
ALTER TABLE spoolman_history ADD COLUMN section INTEGER NOT NULL DEFAULT 0;
DROP INDEX spoolman_booking_match;
CREATE INDEX spoolman_booking_match ON spoolman_history(position,job,section,spool_id,state,retried,reason);
