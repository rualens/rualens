-- +goose Up
-- Notifications sent for an alert, oldest first: the state notified, when,
-- and the names of the channels it was sent to.
ALTER TABLE alerts ADD COLUMN notifications jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE alerts DROP COLUMN notifications;
