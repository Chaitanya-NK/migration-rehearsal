-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE organizations ADD COLUMN keep_months integer NOT NULL DEFAULT 12;

COMMENT ON COLUMN organizations.keep_months IS 'Older rehearsals are deleted, together with their reports.';

-- +goose Down
SET lock_timeout = '2s';
ALTER TABLE organizations DROP COLUMN keep_months;
