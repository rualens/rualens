-- +goose Up
-- Whether DKIM and SPF passed for any domain, aligned or not, and the first
-- policy override reason, to tell apart the causes of DMARC failures. The
-- rollup is rebuilt from the stored records.
ALTER TABLE daily_stats DROP CONSTRAINT daily_stats_pkey;
DELETE FROM daily_stats;
ALTER TABLE daily_stats
    ADD COLUMN dkim_pass boolean NOT NULL DEFAULT false,
    ADD COLUMN spf_pass boolean NOT NULL DEFAULT false,
    ADD COLUMN override text NOT NULL DEFAULT '';
INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned,
                         dkim_pass, spf_pass, override, messages)
SELECT r.org_id, r.domain_id, (r.date_begin AT TIME ZONE 'UTC')::date, rec.source_ip, rec.disposition,
       rec.dkim_aligned, rec.spf_aligned,
       rec.dkim_aligned OR rec.dkim_results @> '[{"result": "pass"}]',
       rec.spf_aligned OR rec.spf_results @> '[{"result": "pass"}]',
       coalesce(rec.reasons -> 0 ->> 'type', ''), sum(rec.count)
FROM aggregate_records rec JOIN aggregate_reports r ON r.id = rec.report_id
GROUP BY 1, 2, 3, 4, 5, 6, 7, 8, 9, 10;
ALTER TABLE daily_stats ADD PRIMARY KEY
    (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, dkim_pass, spf_pass, override);

-- +goose Down
ALTER TABLE daily_stats DROP CONSTRAINT daily_stats_pkey;
DELETE FROM daily_stats;
ALTER TABLE daily_stats DROP COLUMN dkim_pass, DROP COLUMN spf_pass, DROP COLUMN override;
INSERT INTO daily_stats (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned, messages)
SELECT r.org_id, r.domain_id, (r.date_begin AT TIME ZONE 'UTC')::date, rec.source_ip, rec.disposition,
       rec.dkim_aligned, rec.spf_aligned, sum(rec.count)
FROM aggregate_records rec JOIN aggregate_reports r ON r.id = rec.report_id
GROUP BY 1, 2, 3, 4, 5, 6, 7;
ALTER TABLE daily_stats ADD PRIMARY KEY (org_id, domain_id, day, source_ip, disposition, dkim_aligned, spf_aligned);
