-- +goose Up
ALTER TABLE mail_domains ADD COLUMN delete_requested BOOLEAN NOT NULL DEFAULT false;

CREATE INDEX mail_domains_delete_requested_idx
    ON mail_domains(subscription_id, id) WHERE delete_requested;

-- +goose Down
DROP INDEX IF EXISTS mail_domains_delete_requested_idx;
ALTER TABLE mail_domains DROP COLUMN IF EXISTS delete_requested;
