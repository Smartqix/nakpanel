-- +goose Up
ALTER TABLE reseller_accounts
    ADD COLUMN notification_host text NOT NULL DEFAULT '' CHECK (length(notification_host)<=253),
    ADD COLUMN notification_from text NOT NULL DEFAULT '' CHECK (length(notification_from)<=254);
CREATE UNIQUE INDEX reseller_notification_host ON reseller_accounts (lower(notification_host)) WHERE notification_host<>'';
CREATE UNIQUE INDEX reseller_notification_from ON reseller_accounts (lower(notification_from)) WHERE notification_from<>'';

-- +goose Down
ALTER TABLE reseller_accounts DROP COLUMN notification_host, DROP COLUMN notification_from;
