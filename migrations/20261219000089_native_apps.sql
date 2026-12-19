-- +goose Up
ALTER TABLE php_applications ADD COLUMN native_reserved boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT native_requires_classic CHECK (NOT native_reserved OR (hosting_mode='classic' AND active_deployment_id IS NULL));

-- +goose Down
ALTER TABLE php_applications DROP CONSTRAINT native_requires_classic, DROP COLUMN native_reserved;
