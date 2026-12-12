-- +goose Up
-- When receivers first and last saw signatures of a domain with each DKIM
-- selector in aggregate reports, kept by ingest. It outlives the reports
-- removed by retention.
CREATE TABLE dkim_selector_usage (
    domain_id  uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    selector   text NOT NULL,
    first_seen timestamptz NOT NULL,
    last_seen  timestamptz NOT NULL,
    PRIMARY KEY (domain_id, selector)
);

INSERT INTO dkim_selector_usage (domain_id, selector, first_seen, last_seen)
SELECT ar.domain_id, lower(res->>'selector'), min(ar.date_begin), max(ar.date_end)
FROM aggregate_reports ar
JOIN domains d ON d.id = ar.domain_id
JOIN aggregate_records rec ON rec.report_id = ar.id
CROSS JOIN LATERAL jsonb_array_elements(rec.dkim_results) res
WHERE lower(res->>'domain') = lower(d.name) AND coalesce(res->>'selector', '') <> ''
GROUP BY 1, 2;

-- +goose Down
DROP TABLE dkim_selector_usage;
