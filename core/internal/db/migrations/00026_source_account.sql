-- +goose Up
-- The account an OAuth source signed in with, and indexes to count the
-- reports each source imported.
ALTER TABLE sources ADD COLUMN account text NOT NULL DEFAULT '';
CREATE INDEX aggregate_reports_source_id_idx ON aggregate_reports (source_id) WHERE source_id IS NOT NULL;
CREATE INDEX forensic_reports_source_id_idx ON forensic_reports (source_id) WHERE source_id IS NOT NULL;
CREATE INDEX tls_reports_source_id_idx ON tls_reports (source_id) WHERE source_id IS NOT NULL;

-- +goose Down
DROP INDEX tls_reports_source_id_idx;
DROP INDEX forensic_reports_source_id_idx;
DROP INDEX aggregate_reports_source_id_idx;
ALTER TABLE sources DROP COLUMN account;
