-- +goose Up
-- Snapshots cover any checked record type, and records that exist under
-- several names for a domain (e.g. one DKIM key per selector) are told
-- apart by name. Records with a single name per domain use ''.
ALTER TABLE dns_snapshots DROP CONSTRAINT dns_snapshots_record_type_check;
ALTER TABLE dns_snapshots ADD COLUMN name text NOT NULL DEFAULT '';
DROP INDEX dns_snapshots_domain_idx;
CREATE INDEX dns_snapshots_domain_idx ON dns_snapshots (domain_id, record_type, name, id DESC);

-- +goose Down
DROP INDEX dns_snapshots_domain_idx;
CREATE INDEX dns_snapshots_domain_idx ON dns_snapshots (domain_id, record_type, id DESC);
DELETE FROM dns_snapshots WHERE record_type NOT IN ('dmarc', 'spf') OR name <> '';
ALTER TABLE dns_snapshots DROP COLUMN name;
ALTER TABLE dns_snapshots ADD CONSTRAINT dns_snapshots_record_type_check CHECK (record_type IN ('dmarc', 'spf'));
