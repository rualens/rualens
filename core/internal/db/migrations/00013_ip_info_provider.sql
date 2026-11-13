-- +goose Up
-- Key of the sending provider (internal/providers) an IP belongs to, empty
-- when unknown. Set by the enricher; the worker refreshes it when the
-- provider catalog changes.
ALTER TABLE ip_info ADD COLUMN provider text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ip_info DROP COLUMN provider;
