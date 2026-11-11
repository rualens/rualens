-- +goose Up
-- Org-level destinations that alerts and digests are delivered to.
CREATE TABLE notification_channels (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name       text NOT NULL,
    kind       text NOT NULL CHECK (kind IN ('email', 'webhook')),
    -- Non-secret settings (e.g. email recipients, webhook URL).
    config     jsonb NOT NULL DEFAULT '{}',
    -- AES-GCM encrypted JSON with credentials (e.g. webhook signing secret).
    secret     bytea,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX notification_channels_org_idx ON notification_channels (org_id);

-- +goose Down
DROP TABLE notification_channels;
