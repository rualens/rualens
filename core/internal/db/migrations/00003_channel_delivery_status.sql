-- +goose Up
-- Outcome of the last delivery attempt to a channel.
ALTER TABLE notification_channels
    ADD COLUMN last_delivery_at     timestamptz,
    ADD COLUMN last_delivery_status text NOT NULL DEFAULT 'none' CHECK (last_delivery_status IN ('none', 'ok', 'error')),
    ADD COLUMN last_delivery_error  text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE notification_channels
    DROP COLUMN last_delivery_at,
    DROP COLUMN last_delivery_status,
    DROP COLUMN last_delivery_error;
