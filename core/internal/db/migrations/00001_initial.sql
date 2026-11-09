-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

-- Key/value settings managed by the application (e.g. the OIDC client id
-- written by the Zitadel bootstrap).
CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Users are provisioned just-in-time from the OIDC provider.
CREATE TABLE users (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    issuer         text NOT NULL,
    subject        text NOT NULL,
    email          citext NOT NULL DEFAULT '',
    email_verified boolean NOT NULL DEFAULT false,
    name           text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    synced_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (issuer, subject)
);

CREATE TABLE organizations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('owner', 'admin', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX memberships_user_idx ON memberships (user_id);

CREATE TABLE invitations (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id      uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    email       citext NOT NULL,
    role        text NOT NULL CHECK (role IN ('owner', 'admin', 'viewer')),
    invited_by  uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, email)
);
CREATE INDEX invitations_email_idx ON invitations (email);

CREATE TABLE domains (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name       citext NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, name)
);

-- Mailboxes and APIs reports are collected from.
CREATE TABLE sources (
    id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id                uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name                  text NOT NULL,
    kind                  text NOT NULL CHECK (kind IN ('imap', 'gmail', 'msgraph')),
    -- Non-secret connection settings.
    config                jsonb NOT NULL DEFAULT '{}',
    -- AES-GCM encrypted JSON with credentials.
    secret                bytea,
    -- Connector cursor (e.g. IMAP UIDVALIDITY/last UID).
    state                 jsonb NOT NULL DEFAULT '{}',
    enabled               boolean NOT NULL DEFAULT true,
    poll_interval_seconds integer NOT NULL DEFAULT 900 CHECK (poll_interval_seconds >= 60),
    next_poll_at          timestamptz NOT NULL DEFAULT now(),
    running_since         timestamptz,
    last_run_at           timestamptz,
    last_status           text NOT NULL DEFAULT 'pending',
    last_error            text NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sources_org_idx ON sources (org_id);
CREATE INDEX sources_due_idx ON sources (next_poll_at) WHERE enabled;

CREATE TABLE aggregate_reports (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id          uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    domain_id       uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    source_id       uuid REFERENCES sources (id) ON DELETE SET NULL,
    reporter_org    text NOT NULL,
    reporter_email  text NOT NULL DEFAULT '',
    reporter_extra  text NOT NULL DEFAULT '',
    report_id       text NOT NULL,
    date_begin      timestamptz NOT NULL,
    date_end        timestamptz NOT NULL,
    policy_domain   text NOT NULL,
    policy_adkim    text NOT NULL DEFAULT '',
    policy_aspf     text NOT NULL DEFAULT '',
    policy_p        text NOT NULL DEFAULT '',
    policy_sp       text NOT NULL DEFAULT '',
    policy_np       text NOT NULL DEFAULT '',
    policy_pct      integer,
    policy_fo       text NOT NULL DEFAULT '',
    errors          text[] NOT NULL DEFAULT '{}',
    record_count    integer NOT NULL,
    message_count   bigint NOT NULL,
    compliant_count bigint NOT NULL,
    -- gzip-compressed original XML.
    raw             bytea NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, reporter_org, report_id, policy_domain)
);
CREATE INDEX aggregate_reports_org_date_idx ON aggregate_reports (org_id, date_begin DESC);
CREATE INDEX aggregate_reports_domain_date_idx ON aggregate_reports (domain_id, date_begin DESC);

CREATE TABLE aggregate_records (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    report_id     uuid NOT NULL REFERENCES aggregate_reports (id) ON DELETE CASCADE,
    source_ip     inet NOT NULL,
    count         bigint NOT NULL,
    disposition   text NOT NULL,
    dkim_aligned  boolean NOT NULL,
    spf_aligned   boolean NOT NULL,
    header_from   text NOT NULL DEFAULT '',
    envelope_from text NOT NULL DEFAULT '',
    envelope_to   text NOT NULL DEFAULT '',
    reasons       jsonb NOT NULL DEFAULT '[]',
    dkim_results  jsonb NOT NULL DEFAULT '[]',
    spf_results   jsonb NOT NULL DEFAULT '[]'
);
CREATE INDEX aggregate_records_report_idx ON aggregate_records (report_id);
CREATE INDEX aggregate_records_ip_idx ON aggregate_records (source_ip);

-- Pre-aggregated daily statistics used by dashboards. Rows are added to
-- incrementally as reports are ingested.
CREATE TABLE daily_stats (
    org_id       uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    domain_id    uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    day          date NOT NULL,
    source_ip    inet NOT NULL,
    disposition  text NOT NULL,
    dkim_aligned boolean NOT NULL,
    spf_aligned  boolean NOT NULL,
    messages     bigint NOT NULL,
    PRIMARY KEY (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned)
);
CREATE INDEX daily_stats_org_day_idx ON daily_stats (org_id, day);

CREATE TABLE forensic_reports (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id             uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    domain_id          uuid REFERENCES domains (id) ON DELETE CASCADE,
    source_id          uuid REFERENCES sources (id) ON DELETE SET NULL,
    sha256             bytea NOT NULL,
    feedback_type      text NOT NULL DEFAULT '',
    user_agent         text NOT NULL DEFAULT '',
    reporter           text NOT NULL DEFAULT '',
    arrival_date       timestamptz,
    report_date        timestamptz,
    source_ip          inet,
    reported_domain    text NOT NULL DEFAULT '',
    original_mail_from text NOT NULL DEFAULT '',
    original_rcpt_to   text NOT NULL DEFAULT '',
    original_from      text NOT NULL DEFAULT '',
    original_subject   text NOT NULL DEFAULT '',
    auth_failure       text NOT NULL DEFAULT '',
    delivery_result    text NOT NULL DEFAULT '',
    dkim_domain        text NOT NULL DEFAULT '',
    dkim_selector      text NOT NULL DEFAULT '',
    spf_dns            text NOT NULL DEFAULT '',
    identity_alignment text NOT NULL DEFAULT '',
    auth_results       text NOT NULL DEFAULT '',
    original_headers   text NOT NULL DEFAULT '',
    -- gzip-compressed original report message.
    raw                bytea NOT NULL,
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, sha256)
);
CREATE INDEX forensic_reports_org_date_idx ON forensic_reports (org_id, created_at DESC);

-- Shared, non-tenant cache of public information about source IPs.
CREATE TABLE ip_info (
    ip         inet PRIMARY KEY,
    ptr        text NOT NULL DEFAULT '',
    asn        bigint,
    as_org     text NOT NULL DEFAULT '',
    country    text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE ip_info;
DROP TABLE forensic_reports;
DROP TABLE daily_stats;
DROP TABLE aggregate_records;
DROP TABLE aggregate_reports;
DROP TABLE sources;
DROP TABLE domains;
DROP TABLE invitations;
DROP TABLE memberships;
DROP TABLE organizations;
DROP TABLE users;
DROP TABLE settings;
