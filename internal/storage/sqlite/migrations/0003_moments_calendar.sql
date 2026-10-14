-- The shared calendar («Планы») and its subscription feeds.
--
-- This migration is additive only: it creates two new tables and never
-- touches an existing one. Dates are civil "YYYY-MM-DD" text (sortable as
-- text) and times minutes after midnight, both in the IANA zone of the
-- moment, because a plan for 19:00 must stay at 19:00 across DST changes;
-- instants are derived in Go. Other times are INTEGER unix milliseconds.

CREATE TABLE moments (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    title        TEXT    NOT NULL,
    why          TEXT    NOT NULL DEFAULT '',
    start_date   TEXT    NOT NULL CHECK (start_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
    end_date     TEXT    CHECK (end_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' AND end_date > start_date),
    start_min    INTEGER CHECK (start_min BETWEEN 0 AND 1439),
    end_min      INTEGER CHECK (end_min BETWEEN 0 AND 1439 AND end_min > start_min),
    tz           TEXT    NOT NULL CHECK (length(tz) BETWEEN 1 AND 64),
    repeat       TEXT    NOT NULL CHECK (repeat IN ('none', 'yearly')),
    remind_min   INTEGER CHECK (remind_min IN (0, 60, 1440, 10080)),
    for_user     INTEGER CHECK (for_user > 0),
    wish_id      INTEGER REFERENCES wishes (id) ON DELETE SET NULL,
    author_id    INTEGER NOT NULL,
    sequence     INTEGER NOT NULL DEFAULT 0 CHECK (sequence >= 0),
    -- The start (ms) of the occurrence whose reminder was sent; claiming it
    -- with a conditional UPDATE sends each reminder at most once, also
    -- across restarts.
    reminded_for INTEGER,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    -- Several days only for all-day moments, an end time only with a time,
    -- and «за час» only for timed moments.
    CHECK (end_date IS NULL OR start_min IS NULL),
    CHECK (end_min IS NULL OR start_min IS NOT NULL),
    CHECK (remind_min IS NOT 60 OR start_min IS NOT NULL)
) STRICT;

-- The agenda order: by date, all-day (NULL time) first, then by time.
CREATE INDEX moments_by_date ON moments (start_date, start_min, id);
CREATE INDEX moments_by_wish ON moments (wish_id);

-- One row per person who ever subscribed. The secret feed address is an
-- HMAC of the user and the generation, so no secret is stored here: a new
-- generation is a new address, and an address given up never comes back.
CREATE TABLE calendar_feeds (
    user_id      INTEGER PRIMARY KEY,
    generation   INTEGER NOT NULL CHECK (generation > 0),
    active       INTEGER NOT NULL CHECK (active IN (0, 1)),
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
) STRICT;
