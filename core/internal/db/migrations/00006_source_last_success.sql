-- +goose Up
-- When the source last fetched successfully.
ALTER TABLE sources ADD COLUMN last_success_at timestamptz;
UPDATE sources SET last_success_at = last_run_at WHERE last_status = 'ok';

-- +goose Down
ALTER TABLE sources DROP COLUMN last_success_at;
