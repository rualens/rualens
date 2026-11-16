-- +goose Up
-- The address of the mailbox a source reads, when only the provider knows it
-- (Gmail, Microsoft 365 without a shared mailbox). Set by the worker.
ALTER TABLE sources ADD COLUMN mailbox_address text NOT NULL DEFAULT '';

-- Domains linked to a source by hand, for rua addresses that reach its
-- mailbox through an alias or a forward.
CREATE TABLE source_domains (
    source_id  uuid NOT NULL REFERENCES sources (id) ON DELETE CASCADE,
    domain_id  uuid NOT NULL REFERENCES domains (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (source_id, domain_id)
);
CREATE INDEX source_domains_domain_idx ON source_domains (domain_id);

-- +goose Down
DROP TABLE source_domains;
ALTER TABLE sources DROP COLUMN mailbox_address;
