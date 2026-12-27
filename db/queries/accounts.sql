-- People can change their login, name and picture on GitHub, but not their ID.
-- name: SaveUser :one
INSERT INTO users (id, github_id, login, name, email, avatar_url, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (github_id) DO UPDATE
SET login = excluded.login, name = excluded.name, email = excluded.email, avatar_url = excluded.avatar_url
RETURNING id;

-- name: CountMemberships :one
SELECT count(*) FROM memberships WHERE user_id = $1;

-- An organization without members holds the rehearsals from before there were accounts.
-- name: FindAbandonedOrganization :one
SELECT o.id FROM organizations o
WHERE NOT EXISTS (SELECT 1 FROM memberships m WHERE m.org_id = o.id)
ORDER BY o.created_at LIMIT 1
FOR UPDATE SKIP LOCKED;

-- name: CreateOrganization :exec
INSERT INTO organizations (id, name, created_at) VALUES ($1, $2, $3);

-- name: AddMember :exec
INSERT INTO memberships (org_id, user_id, role, invited, created_at) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (org_id, user_id) DO NOTHING;

-- Without a wish, a session starts in the team where they worked last.
-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, org_id, created_at, expires_at) VALUES ($1, $2, coalesce(
    sqlc.narg(org_id)::uuid,
    (SELECT m.org_id FROM memberships m WHERE m.user_id = $2 ORDER BY m.active_at DESC NULLS LAST, m.created_at LIMIT 1)
), $3, $4);

-- name: GetSession :one
SELECT sqlc.embed(u), sqlc.embed(o), m.role, m.active_at
FROM sessions s
JOIN users u ON u.id = s.user_id
JOIN memberships m ON m.user_id = u.id
JOIN organizations o ON o.id = m.org_id
WHERE s.token_hash = sqlc.arg(token_hash) AND s.expires_at > sqlc.arg(now)
ORDER BY coalesce(m.org_id = s.org_id, false) DESC, m.created_at
LIMIT 1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteOldSessions :exec
DELETE FROM sessions WHERE expires_at <= sqlc.arg(now);

-- name: SaveActivity :exec
UPDATE memberships SET active_at = sqlc.arg(now)::timestamptz WHERE org_id = sqlc.arg(org_id) AND user_id = sqlc.arg(user_id);

-- name: IsInvited :one
SELECT EXISTS (
    SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.github_id = sqlc.arg(github_id) AND m.invited
);
