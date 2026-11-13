-- +goose Up
-- Senders an organization marks as legitimate: a known provider (key from
-- internal/providers) or an IP range, for one domain or all of them.
CREATE TABLE approved_senders (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    domain_id  uuid REFERENCES domains (id) ON DELETE CASCADE,
    provider   text,
    ip_range   cidr,
    note       text NOT NULL DEFAULT '',
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((provider IS NULL) <> (ip_range IS NULL))
);
CREATE INDEX approved_senders_org_idx ON approved_senders (org_id);
CREATE UNIQUE INDEX approved_senders_unique_idx
    ON approved_senders (org_id, coalesce(domain_id, '00000000-0000-0000-0000-000000000000'), coalesce(provider, ''), coalesce(ip_range, '0.0.0.0/32'));

-- +goose Down
DROP TABLE approved_senders;
