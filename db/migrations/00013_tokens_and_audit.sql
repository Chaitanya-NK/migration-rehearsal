-- +goose Up
SET lock_timeout = '2s';
CREATE TABLE api_tokens (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (name <> ''),
    token_hash bytea       NOT NULL UNIQUE,
    hint       text        NOT NULL,
    can_run    boolean     NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at    timestamptz
);
CREATE INDEX api_tokens_org_id_idx ON api_tokens (org_id);
CREATE INDEX api_tokens_user_id_idx ON api_tokens (user_id);

COMMENT ON TABLE api_tokens IS 'For programs. A token works for as long as its user is in the team, and can do less than they can.';
COMMENT ON COLUMN api_tokens.hint IS 'The last characters, so that people can tell their tokens apart.';

CREATE TABLE audit_events (
    id         uuid        PRIMARY KEY,
    org_id     uuid        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    person     text        NOT NULL,
    token      text        NOT NULL,
    action     text        NOT NULL,
    target     text        NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX audit_events_org_id_idx ON audit_events (org_id, id DESC);
CREATE INDEX audit_events_created_at_idx ON audit_events (created_at);

COMMENT ON TABLE audit_events IS 'Who changed what. It keeps names and no IDs, so it still makes sense after somebody has left.';

-- +goose Down
SET lock_timeout = '2s';
DROP TABLE audit_events, api_tokens;
