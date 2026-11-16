-- +goose Up
-- When the last periodic DNS check of the domain completed without lookup
-- errors; null before the first one.
ALTER TABLE domains ADD COLUMN dns_checked_at timestamptz;

-- +goose Down
ALTER TABLE domains DROP COLUMN dns_checked_at;
