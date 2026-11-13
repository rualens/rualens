-- +goose Up
-- One rule per organization and alert type. Default rules are created
-- disabled and enabled when the organization's first channel is created,
-- unless a user edited them.
CREATE TABLE alert_rules (
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    type       text NOT NULL,
    enabled    boolean NOT NULL DEFAULT false,
    -- Type-specific thresholds.
    params     jsonb NOT NULL DEFAULT '{}',
    edited     boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, type)
);

-- Channels notified by a rule.
CREATE TABLE alert_rule_channels (
    org_id     uuid NOT NULL,
    type       text NOT NULL,
    channel_id uuid NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
    PRIMARY KEY (org_id, type, channel_id),
    FOREIGN KEY (org_id, type) REFERENCES alert_rules (org_id, type) ON DELETE CASCADE
);

-- One row per alert occurrence: when a resolved subject fires again, a new
-- alert opens.
CREATE TABLE alerts (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id         uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    type           text NOT NULL,
    -- What the alert is about within its type (domain id, source id, IP…).
    subject        text NOT NULL,
    summary        text NOT NULL,
    details        jsonb NOT NULL DEFAULT '{}',
    state          text NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'resolved')),
    opened_at      timestamptz NOT NULL DEFAULT now(),
    resolved_at    timestamptz,
    -- Last state channels were notified of; differs from state while a
    -- notification is pending.
    notified_state text NOT NULL DEFAULT 'none' CHECK (notified_state IN ('none', 'open', 'resolved'))
);
CREATE UNIQUE INDEX alerts_open_subject_idx ON alerts (org_id, type, subject) WHERE state = 'open';
CREATE INDEX alerts_org_idx ON alerts (org_id, opened_at DESC);
CREATE INDEX alerts_pending_idx ON alerts (org_id) WHERE notified_state <> state;

-- Next periodic alert evaluation, claimed by the scheduler.
ALTER TABLE organizations ADD COLUMN alerts_next_at timestamptz NOT NULL DEFAULT now();

-- +goose Down
ALTER TABLE organizations DROP COLUMN alerts_next_at;
DROP TABLE alerts;
DROP TABLE alert_rule_channels;
DROP TABLE alert_rules;
