-- +goose Up
-- SMTP TLS reports (RFC 8460).
CREATE TABLE tls_reports (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id        uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    -- The domain of the report's first policy, the one it was sent for.
    domain_id     uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    source_id     uuid REFERENCES sources (id) ON DELETE SET NULL,
    reporter_org  text NOT NULL,
    contact_info  text NOT NULL DEFAULT '',
    report_id     text NOT NULL,
    date_begin    timestamptz NOT NULL,
    date_end      timestamptz NOT NULL,
    successful    bigint NOT NULL,
    failed        bigint NOT NULL,
    -- gzip-compressed original JSON; NULL once purged by retention.
    raw           bytea,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, reporter_org, report_id)
);
CREATE INDEX tls_reports_org_date_idx ON tls_reports (org_id, date_begin DESC);
CREATE INDEX tls_reports_domain_date_idx ON tls_reports (domain_id, date_begin DESC);

CREATE TABLE tls_policies (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    report_id      uuid NOT NULL REFERENCES tls_reports (id) ON DELETE CASCADE,
    -- sts, tlsa or no-policy-found.
    policy_type    text NOT NULL,
    policy_domain  text NOT NULL,
    policy_strings text[] NOT NULL DEFAULT '{}',
    mx_hosts       text[] NOT NULL DEFAULT '{}',
    successful     bigint NOT NULL,
    failed         bigint NOT NULL
);
CREATE INDEX tls_policies_report_idx ON tls_policies (report_id);

CREATE TABLE tls_failures (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    policy_id       bigint NOT NULL REFERENCES tls_policies (id) ON DELETE CASCADE,
    result_type     text NOT NULL,
    sending_mta_ip  inet,
    receiving_mx    text NOT NULL DEFAULT '',
    receiving_helo  text NOT NULL DEFAULT '',
    receiving_ip    inet,
    sessions        bigint NOT NULL,
    reason_code     text NOT NULL DEFAULT '',
    additional_info text NOT NULL DEFAULT ''
);
CREATE INDEX tls_failures_policy_idx ON tls_failures (policy_id);

-- Daily rollup of TLS sessions by domain, policy type and result: 'success',
-- a failure result type, or 'unspecified' for failures without details.
-- receiving_mx is empty for successes.
CREATE TABLE tls_daily_stats (
    org_id       uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    domain_id    uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    day          date NOT NULL,
    policy_type  text NOT NULL,
    result       text NOT NULL,
    receiving_mx text NOT NULL,
    sessions     bigint NOT NULL,
    PRIMARY KEY (org_id, domain_id, day, policy_type, result, receiving_mx)
);
CREATE INDEX tls_daily_stats_org_day_idx ON tls_daily_stats (org_id, day);

-- +goose Down
DROP TABLE tls_daily_stats;
DROP TABLE tls_failures;
DROP TABLE tls_policies;
DROP TABLE tls_reports;
