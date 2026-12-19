-- +goose Up
ALTER TABLE wordpress_instances
    ADD COLUMN update_actor_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ADD COLUMN last_automatic_update_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE wordpress_instances
    DROP COLUMN last_automatic_update_at,
    DROP COLUMN update_actor_id;
