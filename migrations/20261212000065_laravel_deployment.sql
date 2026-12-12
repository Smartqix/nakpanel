-- +goose Up
-- Preserve the backup reference for audit even after retention removes the archive.
ALTER TABLE php_deployments
    ADD COLUMN migration_backup_id bigint CHECK (migration_backup_id > 0),
    ADD COLUMN migration_claimed_at timestamptz,
    ADD CONSTRAINT php_migration_requires_backup CHECK (migration_claimed_at IS NULL OR migration_backup_id IS NOT NULL);

ALTER TABLE php_workers ADD CONSTRAINT php_one_scheduler_process
    CHECK (NOT (script='artisan' AND arguments @> '["schedule:work"]'::jsonb) OR processes=1);
CREATE UNIQUE INDEX php_one_scheduler_per_application ON php_workers(application_id)
    WHERE script='artisan' AND arguments @> '["schedule:work"]'::jsonb;

-- +goose Down
DROP INDEX php_one_scheduler_per_application;
ALTER TABLE php_workers DROP CONSTRAINT php_one_scheduler_process;
ALTER TABLE php_deployments DROP COLUMN migration_claimed_at, DROP COLUMN migration_backup_id;
