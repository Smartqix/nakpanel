-- +goose Up
-- Operator-approved repository identifiers only. No paths or credentials.
CREATE TABLE incremental_backup_schedules (
    site_id bigint PRIMARY KEY REFERENCES sites(id) ON DELETE CASCADE,
    subscription_id bigint NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
    customer_id bigint NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    repository_id text NOT NULL UNIQUE CHECK (repository_id ~ '^[0-9a-f]{32}$'),
    storage text NOT NULL CHECK (storage IN ('local','sftp')),
    max_source_mb integer NOT NULL CHECK (max_source_mb BETWEEN 1 AND 102400),
    max_snapshots integer NOT NULL CHECK (max_snapshots BETWEEN 1 AND 1000),
    frequency_hours integer NOT NULL DEFAULT 24 CHECK (frequency_hours IN (6,24,168)),
    enabled boolean NOT NULL DEFAULT false,
    revision bigint NOT NULL DEFAULT 1,
    next_at timestamptz,
    started_at timestamptz,
    verified_at timestamptz,
    last_snapshot text,
    last_status text NOT NULL DEFAULT 'waiting' CHECK (last_status IN ('waiting','running','verified','failed','blocked','capacity')),
    used_snapshots integer NOT NULL DEFAULT 0 CHECK (used_snapshots>=0),
    last_bytes bigint NOT NULL DEFAULT 0 CHECK (last_bytes>=0),
    CHECK (enabled=(next_at IS NOT NULL))
);

-- +goose Down
DROP TABLE incremental_backup_schedules;
