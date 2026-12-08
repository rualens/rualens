-- +goose Up
-- Accounts at DNS providers through which RuaLens changes the records of an
-- organization's domains.
CREATE TABLE dns_connections (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id       uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name         text NOT NULL,
    -- A provider of internal/dnsprovider, e.g. cloudflare.
    kind         text NOT NULL,
    -- Field values that are not secret.
    config       jsonb NOT NULL DEFAULT '{}',
    -- AES-GCM encrypted JSON of the secret field values, bound to the id.
    secret       bytea NOT NULL,
    -- The zones the account serves, lowercase without the final dot: listed
    -- by the provider, or entered by hand when manual_zones is set.
    zones        text[] NOT NULL DEFAULT '{}',
    manual_zones boolean NOT NULL DEFAULT false,
    -- When the credentials were last checked, and the error then, if any.
    checked_at   timestamptz,
    last_error   text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX dns_connections_org_idx ON dns_connections (org_id);

-- +goose Down
DROP TABLE dns_connections;
