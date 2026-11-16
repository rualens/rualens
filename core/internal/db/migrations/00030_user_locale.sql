-- +goose Up
-- The user's language, a BCP 47 tag; NULL follows the browser.
ALTER TABLE users ADD COLUMN locale text;

-- +goose Down
ALTER TABLE users DROP COLUMN locale;
