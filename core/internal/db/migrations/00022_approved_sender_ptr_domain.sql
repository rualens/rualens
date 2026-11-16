-- +goose Up
-- Approved senders can also be a reverse DNS domain: every IP whose PTR is
-- that domain or a subdomain of it, including IPs seen later.
ALTER TABLE approved_senders ADD COLUMN ptr_domain text;
ALTER TABLE approved_senders DROP CONSTRAINT approved_senders_check;
ALTER TABLE approved_senders ADD CONSTRAINT approved_senders_one_kind CHECK (num_nonnulls(provider, ip_range, ptr_domain) = 1);
DROP INDEX approved_senders_unique_idx;
CREATE UNIQUE INDEX approved_senders_unique_idx
    ON approved_senders (org_id, coalesce(domain_id, '00000000-0000-0000-0000-000000000000'), coalesce(provider, ''),
        coalesce(ip_range, '0.0.0.0/32'), coalesce(ptr_domain, ''));

-- +goose Down
DELETE FROM approved_senders WHERE ptr_domain IS NOT NULL;
DROP INDEX approved_senders_unique_idx;
CREATE UNIQUE INDEX approved_senders_unique_idx
    ON approved_senders (org_id, coalesce(domain_id, '00000000-0000-0000-0000-000000000000'), coalesce(provider, ''), coalesce(ip_range, '0.0.0.0/32'));
ALTER TABLE approved_senders DROP CONSTRAINT approved_senders_one_kind;
ALTER TABLE approved_senders ADD CONSTRAINT approved_senders_check CHECK ((provider IS NULL) <> (ip_range IS NULL));
ALTER TABLE approved_senders DROP COLUMN ptr_domain;
