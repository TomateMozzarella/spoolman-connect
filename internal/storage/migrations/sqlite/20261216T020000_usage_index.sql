ALTER TABLE spoolman_positions ADD COLUMN stats_generation BIGINT NOT NULL DEFAULT 0;
UPDATE spoolman_positions SET stats_generation=COALESCE(json_extract(body,'$.stats_generation'),0);
ALTER TABLE spoolman_usage_days ADD COLUMN mm DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE spoolman_usage_days ADD COLUMN grams DOUBLE PRECISION NOT NULL DEFAULT 0;
ALTER TABLE spoolman_usage_days ADD COLUMN unknown_mm DOUBLE PRECISION NOT NULL DEFAULT 0;
UPDATE spoolman_usage_days SET mm=COALESCE(json_extract(body, '$.total.mm'), 0), grams=COALESCE(json_extract(body, '$.total.grams'), 0), unknown_mm=COALESCE(json_extract(body, '$.total.unknown_mm'), 0);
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
INSERT INTO spoolman_usage_categories(position,day,kind,name,mm,grams,unknown_mm) SELECT d.position,d.day,'materials',c.key,COALESCE(json_extract(c.value, '$.mm'), 0),COALESCE(json_extract(c.value, '$.grams'), 0),COALESCE(json_extract(c.value, '$.unknown_mm'), 0) FROM spoolman_usage_days d CROSS JOIN json_each(CASE WHEN json_type(d.body,'$.materials')='object' THEN json_extract(d.body,'$.materials') ELSE '{}' END) AS c;
INSERT INTO spoolman_usage_categories(position,day,kind,name,mm,grams,unknown_mm) SELECT d.position,d.day,'colors',c.key,COALESCE(json_extract(c.value, '$.mm'), 0),COALESCE(json_extract(c.value, '$.grams'), 0),COALESCE(json_extract(c.value, '$.unknown_mm'), 0) FROM spoolman_usage_days d CROSS JOIN json_each(CASE WHEN json_type(d.body,'$.colors')='object' THEN json_extract(d.body,'$.colors') ELSE '{}' END) AS c;
