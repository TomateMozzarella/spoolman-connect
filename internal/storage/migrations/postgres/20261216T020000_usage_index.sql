ALTER TABLE spoolman_positions ADD COLUMN stats_generation BIGINT NOT NULL DEFAULT 0;
UPDATE spoolman_positions SET stats_generation=COALESCE((body::jsonb->>'stats_generation')::bigint,0);
ALTER TABLE spoolman_usage_days ADD COLUMN mm DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE spoolman_usage_days ADD COLUMN grams DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE spoolman_usage_days ADD COLUMN unknown_mm DOUBLE PRECISION NOT NULL DEFAULT 0;
UPDATE spoolman_usage_days SET mm=COALESCE((body::jsonb->'total'->>'mm')::double precision,0), grams=COALESCE((body::jsonb->'total'->>'grams')::double precision,0), unknown_mm=COALESCE((body::jsonb->'total'->>'unknown_mm')::double precision,0);
CREATE TABLE spoolman_usage_categories (
    position TEXT NOT NULL,
    day TEXT NOT NULL,
    kind TEXT NOT NULL,
    name TEXT NOT NULL,
    mm DOUBLE PRECISION NOT NULL,
    grams DOUBLE PRECISION NOT NULL,
    unknown_mm DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (position,day,kind,name),
    FOREIGN KEY (position,day) REFERENCES spoolman_usage_days(position,day) ON DELETE CASCADE
);
INSERT INTO spoolman_usage_categories(position,day,kind,name,mm,grams,unknown_mm) SELECT d.position,d.day,'materials',c.key,COALESCE((c.value::jsonb->>'mm')::double precision,0),COALESCE((c.value::jsonb->>'grams')::double precision,0),COALESCE((c.value::jsonb->>'unknown_mm')::double precision,0) FROM spoolman_usage_days d CROSS JOIN jsonb_each(CASE WHEN jsonb_typeof(d.body::jsonb->'materials')='object' THEN d.body::jsonb->'materials' ELSE '{}'::jsonb END) AS c(key,value);
INSERT INTO spoolman_usage_categories(position,day,kind,name,mm,grams,unknown_mm) SELECT d.position,d.day,'colors',c.key,COALESCE((c.value::jsonb->>'mm')::double precision,0),COALESCE((c.value::jsonb->>'grams')::double precision,0),COALESCE((c.value::jsonb->>'unknown_mm')::double precision,0) FROM spoolman_usage_days d CROSS JOIN jsonb_each(CASE WHEN jsonb_typeof(d.body::jsonb->'colors')='object' THEN d.body::jsonb->'colors' ELSE '{}'::jsonb END) AS c(key,value);
