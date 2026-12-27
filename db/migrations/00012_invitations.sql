-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE memberships
    ADD COLUMN invited boolean NOT NULL DEFAULT false,
    ADD COLUMN active_at timestamptz;
ALTER TABLE sessions ADD COLUMN org_id uuid;

COMMENT ON COLUMN memberships.invited IS 'Whether an invitation brought them. They may then sign in without being on the list of the server.';
COMMENT ON COLUMN memberships.active_at IS 'When they last worked here, give or take a few minutes.';
COMMENT ON COLUMN sessions.org_id IS 'The team they have chosen. It has no foreign key, because it only counts together with a membership.';

CREATE TABLE invitations (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    token_hash bytea       NOT NULL UNIQUE,
    role       text        NOT NULL CHECK (role IN ('owner', 'member', 'viewer')),
    login      text        NOT NULL,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX invitations_org_id_idx ON invitations (org_id);
CREATE INDEX invitations_created_by_idx ON invitations (created_by);

COMMENT ON TABLE invitations IS 'Links that nobody has used yet. Using one deletes it.';
COMMENT ON COLUMN invitations.login IS 'The only GitHub login that may use it. Empty for anybody with the link.';

-- +goose Down
SET lock_timeout = '2s';
DROP TABLE invitations;
ALTER TABLE sessions DROP COLUMN org_id;
ALTER TABLE memberships DROP COLUMN active_at, DROP COLUMN invited;
