-- +goose Up
-- Invitations expire a week after they are sent; pending ones get a week from
-- now.
ALTER TABLE invitations ADD COLUMN expires_at timestamptz NOT NULL DEFAULT now() + interval '7 days';

-- +goose Down
ALTER TABLE invitations DROP COLUMN expires_at;
