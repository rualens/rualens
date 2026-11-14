-- +goose Up
-- Whether failure reports are stored redacted. Existing organizations keep
-- storing them as received; new ones redact by default.
ALTER TABLE organizations ADD COLUMN forensic_redaction boolean NOT NULL DEFAULT false;
ALTER TABLE organizations ALTER COLUMN forensic_redaction SET DEFAULT true;
ALTER TABLE forensic_reports ADD COLUMN redacted boolean NOT NULL DEFAULT false;
CREATE INDEX forensic_reports_unredacted_idx ON forensic_reports (org_id) WHERE NOT redacted;

-- +goose Down
DROP INDEX forensic_reports_unredacted_idx;
ALTER TABLE forensic_reports DROP COLUMN redacted;
ALTER TABLE organizations DROP COLUMN forensic_redaction;
