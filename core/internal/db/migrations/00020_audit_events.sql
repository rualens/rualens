-- +goose Up
-- Who changed what in each organization. Actors are kept by name too, so
-- events stay readable after the user or token is gone.
CREATE TABLE audit_events (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    org_id         uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    actor_user_id  uuid REFERENCES users (id) ON DELETE SET NULL,
    actor_token_id uuid REFERENCES api_tokens (id) ON DELETE SET NULL,
    actor_name     text NOT NULL DEFAULT '',
    action         text NOT NULL,
    target_type    text NOT NULL DEFAULT '',
    target_id      text NOT NULL DEFAULT '',
    details        jsonb NOT NULL DEFAULT '{}',
    ip             inet,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_events_org_idx ON audit_events (org_id, id DESC);
CREATE INDEX audit_events_org_time_idx ON audit_events (org_id, created_at);

-- Audit events are kept for a year unless the organization sets otherwise.
ALTER TABLE organizations ADD COLUMN retention_audit_days integer DEFAULT 365 CHECK (retention_audit_days > 0);

-- +goose Down
ALTER TABLE organizations DROP COLUMN retention_audit_days;
DROP TABLE audit_events;
