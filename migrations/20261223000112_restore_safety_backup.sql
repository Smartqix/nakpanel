-- +goose Up
ALTER TABLE restore_runs ADD COLUMN safety_backup_id BIGINT REFERENCES backups(id) ON DELETE SET NULL;

-- +goose Down
ALTER TABLE restore_runs DROP COLUMN safety_backup_id;
