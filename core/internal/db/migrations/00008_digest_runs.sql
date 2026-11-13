-- +goose Up
-- Weekly digests claimed for sending, one per organization and week, so
-- several schedulers never send the same digest twice.
CREATE TABLE digest_runs (
    org_id     uuid NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    -- Monday (UTC) of the week the digest covers.
    week       date NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, week)
);

-- +goose Down
DROP TABLE digest_runs;
