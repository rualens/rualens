-- +goose Up
-- Instance administrators manage the settings shared by every organization.
-- The user whose verified email is RUALENS_ADMIN_EMAIL is one without a row.
CREATE TABLE instance_admins (
    user_id    uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    added_by   uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Events without an organization are changes to the instance.
ALTER TABLE audit_events ALTER COLUMN org_id DROP NOT NULL;
CREATE INDEX audit_events_instance_idx ON audit_events (id DESC) WHERE org_id IS NULL;
CREATE INDEX audit_events_instance_time_idx ON audit_events (created_at) WHERE org_id IS NULL;

-- +goose Down
DROP INDEX audit_events_instance_time_idx;
DROP INDEX audit_events_instance_idx;
DELETE FROM audit_events WHERE org_id IS NULL;
ALTER TABLE audit_events ALTER COLUMN org_id SET NOT NULL;
DROP TABLE instance_admins;
