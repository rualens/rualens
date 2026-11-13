-- +goose Up
-- Pending OAuth authorizations of mailbox sources. A row is deleted when its
-- callback arrives.
CREATE TABLE oauth_flows (
    state                 text PRIMARY KEY,
    -- SHA-256 of the nonce in the cookie of the browser that started the flow.
    browser_hash          bytea NOT NULL,
    org_id                uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id               uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind                  text NOT NULL,
    code_verifier         text NOT NULL,
    -- Set when reconnecting an existing source.
    source_id             uuid REFERENCES sources (id) ON DELETE CASCADE,
    -- Settings of the source to create.
    name                  text NOT NULL DEFAULT '',
    config                jsonb NOT NULL DEFAULT '{}',
    poll_interval_seconds integer,
    created_at            timestamptz NOT NULL DEFAULT now(),
    expires_at            timestamptz NOT NULL
);

-- Set when the provider rejected the stored authorization.
ALTER TABLE sources ADD COLUMN needs_reconnect boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE sources DROP COLUMN needs_reconnect;
DROP TABLE oauth_flows;
