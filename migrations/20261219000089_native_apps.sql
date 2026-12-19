-- +goose Up
ALTER TABLE php_applications ADD COLUMN native_revision bigint NOT NULL DEFAULT 0 CHECK (native_revision>=0),
    ADD COLUMN native_reserved boolean GENERATED ALWAYS AS (native_revision>0) STORED,
    ADD CONSTRAINT native_requires_classic CHECK (NOT native_reserved OR (hosting_mode='classic' AND active_deployment_id IS NULL));

-- +goose Down
ALTER TABLE php_applications DROP CONSTRAINT native_requires_classic, DROP COLUMN native_reserved, DROP COLUMN native_revision;
