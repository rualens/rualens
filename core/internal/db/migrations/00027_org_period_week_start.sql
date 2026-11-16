-- +goose Up
-- The period pages open with, as a period preset, and the first day of the
-- week in the date picker.
ALTER TABLE organizations
    ADD COLUMN default_period text NOT NULL DEFAULT '30'
        CHECK (default_period IN ('7', '30', '90', 'this-month', 'last-month', '365')),
    ADD COLUMN week_start text NOT NULL DEFAULT 'monday' CHECK (week_start IN ('monday', 'sunday'));

-- +goose Down
ALTER TABLE organizations DROP COLUMN week_start, DROP COLUMN default_period;
