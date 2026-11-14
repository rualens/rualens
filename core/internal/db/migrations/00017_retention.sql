-- +goose Up
-- How long each organization keeps its data, in days; NULL keeps it forever.
-- Original payloads can be dropped before the parsed reports, which then keep
-- a NULL raw column.
ALTER TABLE organizations
    ADD COLUMN retention_aggregate_days integer CHECK (retention_aggregate_days > 0),
    ADD COLUMN retention_forensic_days  integer CHECK (retention_forensic_days > 0),
    ADD COLUMN retention_raw_days       integer CHECK (retention_raw_days > 0),
    ADD COLUMN retention_stats_days     integer CHECK (retention_stats_days > 0),
    ADD COLUMN retention_next_at        timestamptz NOT NULL DEFAULT now();
ALTER TABLE aggregate_reports ALTER COLUMN raw DROP NOT NULL;
ALTER TABLE forensic_reports ALTER COLUMN raw DROP NOT NULL;
CREATE INDEX aggregate_reports_org_end_idx ON aggregate_reports (org_id, date_end);
CREATE INDEX forensic_reports_org_received_idx ON forensic_reports (org_id, (coalesce(arrival_date, created_at)));

-- +goose Down
DROP INDEX forensic_reports_org_received_idx;
DROP INDEX aggregate_reports_org_end_idx;
UPDATE forensic_reports SET raw = '' WHERE raw IS NULL;
UPDATE aggregate_reports SET raw = '' WHERE raw IS NULL;
ALTER TABLE forensic_reports ALTER COLUMN raw SET NOT NULL;
ALTER TABLE aggregate_reports ALTER COLUMN raw SET NOT NULL;
ALTER TABLE organizations
    DROP COLUMN retention_aggregate_days,
    DROP COLUMN retention_forensic_days,
    DROP COLUMN retention_raw_days,
    DROP COLUMN retention_stats_days,
    DROP COLUMN retention_next_at;
