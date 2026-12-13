-- +goose Up
-- The update check reads the releases from the RuaLens website and stores
-- them under updates.releases; the latest release found on GitHub is no
-- longer read.
DELETE FROM settings WHERE key = 'updates.latest';

-- +goose Down
SELECT 1;
