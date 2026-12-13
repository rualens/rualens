-- +goose Up
-- Whether an instance administrator receives an email about each security
-- release. The administrator of RUALENS_ADMIN_EMAIL, who has no row here,
-- chooses with the settings key instance.admin_email.security_emails.
ALTER TABLE instance_admins ADD COLUMN security_emails boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE instance_admins DROP COLUMN security_emails;
DELETE FROM settings WHERE key IN ('instance.admin_email.security_emails', 'updates.notified');
