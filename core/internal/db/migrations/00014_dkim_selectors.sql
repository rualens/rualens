-- +goose Up
-- DKIM selectors added by hand, checked besides those seen in reports.
CREATE TABLE dkim_selectors (
    domain_id  uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    selector   text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (domain_id, selector)
);

-- +goose Down
DROP TABLE dkim_selectors;
