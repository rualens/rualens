-- +goose Up
-- When the invitation email was last queued; resends are rate limited on it.
ALTER TABLE invitations ADD COLUMN email_sent_at timestamptz;

-- +goose Down
ALTER TABLE invitations DROP COLUMN email_sent_at;
