-- +goose Up
-- No URLs, signing credentials, HTTP responses or customer snapshots.
CREATE TABLE site_webhook_preferences (
    binding bytea PRIMARY KEY CHECK (octet_length(binding)=32),
    site_id bigint NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    revision bigint NOT NULL CHECK(revision>0),
    enabled boolean NOT NULL,
    topics jsonb NOT NULL CHECK(jsonb_typeof(topics)='array')
);

CREATE TABLE site_webhook_delivery (
    binding bytea PRIMARY KEY CHECK (octet_length(binding)=32),
    site_id bigint NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    digest bytea NOT NULL CHECK (octet_length(digest)=32),
    delivery_id text NOT NULL,
    failures integer NOT NULL DEFAULT 0,
    state text NOT NULL CHECK (state IN ('delivering','failed','sent')),
    next_attempt_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE site_webhook_delivery;
DROP TABLE site_webhook_preferences;
