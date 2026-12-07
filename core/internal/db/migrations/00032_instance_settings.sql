-- +goose Up
-- Settings every organization shares, set by instance administrators, one
-- row per group (such as smtp). Environment variables take precedence.
CREATE TABLE instance_settings (
    name       text PRIMARY KEY,
    -- The values of the group's plain fields.
    value      jsonb NOT NULL DEFAULT '{}',
    -- The secret fields, a JSON object sealed with RUALENS_ENCRYPTION_KEY
    -- and bound to the group's name.
    secret     bytea,
    updated_by uuid REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE instance_settings;
