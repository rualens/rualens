-- +goose Up
-- Logo and brand colour an organization sets for its members. The logo is
-- small (at most 512 KB) and stored inline; SVG logos are sanitized first.
ALTER TABLE organizations
    ADD COLUMN brand_color     text CHECK (brand_color ~ '^#[0-9a-f]{6}$'),
    ADD COLUMN logo            bytea,
    ADD COLUMN logo_type       text CHECK (logo_type IN ('image/png', 'image/jpeg', 'image/svg+xml')),
    ADD COLUMN logo_updated_at timestamptz,
    ADD CONSTRAINT organizations_logo_check CHECK ((logo IS NULL) = (logo_type IS NULL));

-- +goose Down
ALTER TABLE organizations
    DROP CONSTRAINT organizations_logo_check,
    DROP COLUMN logo_updated_at,
    DROP COLUMN logo_type,
    DROP COLUMN logo,
    DROP COLUMN brand_color;
