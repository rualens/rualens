-- +goose Up
-- DMARC and SPF records of each domain over time. A row is written when a
-- periodic check finds a value different from the previous snapshot of the
-- same record type, so the table holds the history of changes.
CREATE TABLE dns_snapshots (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    domain_id   uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    record_type text NOT NULL CHECK (record_type IN ('dmarc', 'spf')),
    -- Sorted; empty when no record is published.
    records     text[] NOT NULL,
    checked_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dns_snapshots_domain_idx ON dns_snapshots (domain_id, record_type, id DESC);

-- Next periodic DNS check, claimed by the scheduler.
ALTER TABLE domains ADD COLUMN dns_next_at timestamptz NOT NULL DEFAULT now();

-- +goose Down
ALTER TABLE domains DROP COLUMN dns_next_at;
DROP TABLE dns_snapshots;
