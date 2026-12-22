CREATE TABLE spoolman_metadata (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE spoolman_positions (
    key TEXT PRIMARY KEY,
    body TEXT NOT NULL
);
CREATE TABLE spoolman_history (
    position TEXT NOT NULL REFERENCES spoolman_positions(key) ON DELETE CASCADE,
    ordinal INTEGER NOT NULL,
    body TEXT NOT NULL,
    PRIMARY KEY (position, ordinal)
);
CREATE TABLE spoolman_usage_days (
    position TEXT NOT NULL REFERENCES spoolman_positions(key) ON DELETE CASCADE,
    day TEXT NOT NULL,
    body TEXT NOT NULL,
    PRIMARY KEY (position, day)
);
