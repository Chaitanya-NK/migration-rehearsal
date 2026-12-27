-- +goose Up
CREATE TABLE users (
    id         uuid        PRIMARY KEY,
    github_id  bigint      NOT NULL UNIQUE,
    login      text        NOT NULL,
    name       text        NOT NULL,
    email      text        NOT NULL DEFAULT '',
    avatar_url text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL
);

COMMENT ON COLUMN users.github_id IS 'It never changes, unlike the login. 0 is the local account for development.';

CREATE TABLE organizations (
    id         uuid        PRIMARY KEY,
    name       text        NOT NULL CHECK (name <> ''),
    created_at timestamptz NOT NULL
);

CREATE TABLE memberships (
    org_id     uuid        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text        NOT NULL CHECK (role IN ('owner', 'member', 'viewer')),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (org_id, user_id)
);
CREATE INDEX memberships_user_id_idx ON memberships (user_id);

CREATE TABLE sessions (
    token_hash bytea       PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

COMMENT ON COLUMN sessions.token_hash IS 'SHA-256 of the cookie, so a copy of this table lets nobody in.';

-- Rehearsals from before there were accounts go to an organization without
-- members. The first person who signs in takes it over.
INSERT INTO organizations (id, name, created_at)
SELECT gen_random_uuid(), 'My team', now() WHERE EXISTS (SELECT 1 FROM rehearsals);

ALTER TABLE rehearsals
    ADD COLUMN org_id     uuid REFERENCES organizations (id) ON DELETE CASCADE,
    ADD COLUMN created_by uuid REFERENCES users (id) ON DELETE SET NULL;
UPDATE rehearsals SET org_id = (SELECT id FROM organizations);
ALTER TABLE rehearsals ALTER COLUMN org_id SET NOT NULL;
CREATE INDEX rehearsals_org_id_idx ON rehearsals (org_id, id DESC);
CREATE INDEX rehearsals_created_by_idx ON rehearsals (created_by);

-- +goose Down
ALTER TABLE rehearsals DROP COLUMN created_by, DROP COLUMN org_id;
DROP TABLE sessions, memberships, organizations, users;
