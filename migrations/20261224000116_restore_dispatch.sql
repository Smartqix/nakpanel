-- +goose Up
-- A restore stays pending while the agent works. Persist dispatch separately
-- so a worker restart cannot submit the same destructive action twice.
ALTER TABLE restore_runs ADD COLUMN dispatched_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE restore_runs DROP COLUMN dispatched_at;
