-- Translation jobs. seq is the queue order. Times are Unix nanoseconds;
-- finished_at is NULL while the job is queued or running.
-- source_*, trigger_* and rescan_* are NULL as a group when the job has none.
CREATE TABLE jobs (
    seq               INTEGER PRIMARY KEY AUTOINCREMENT,
    id                TEXT    NOT NULL UNIQUE,
    path              TEXT    NOT NULL,
    status            TEXT    NOT NULL,
    reason            TEXT    NOT NULL,
    output            TEXT    NOT NULL,
    source_language   TEXT,
    source_kind       TEXT,
    source_format     TEXT,
    source_file       TEXT,
    source_track      INTEGER,
    translated_cues   INTEGER NOT NULL,
    total_cues        INTEGER NOT NULL,
    trigger_instance  TEXT,
    trigger_event     TEXT,
    trigger_kind      TEXT,
    trigger_item_id   INTEGER,
    rescan_status     TEXT,
    rescan_reason     TEXT,
    interruptions     INTEGER NOT NULL,
    created_at        INTEGER NOT NULL,
    finished_at       INTEGER
) STRICT;

-- At most one queued or running job per video.
CREATE UNIQUE INDEX jobs_active_path ON jobs (path) WHERE finished_at IS NULL;

-- The history, latest first.
CREATE INDEX jobs_finished ON jobs (finished_at DESC, seq DESC) WHERE finished_at IS NOT NULL;
