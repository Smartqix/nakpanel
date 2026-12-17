-- +goose Up
-- Each subscription has at most one native runtime socket. A pending
-- allocation has no socket until the agent processes its first revision.
ALTER TABLE valkey_instances ADD CONSTRAINT valkey_subscription_socket
    CHECK (socket_path = '' OR socket_path = '/run/nakpanel/valkey/sub-' || subscription_id::text || '/valkey.sock');

-- +goose Down
ALTER TABLE valkey_instances DROP CONSTRAINT valkey_subscription_socket;
