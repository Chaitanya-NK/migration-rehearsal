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
INSERT INTO memberships (org_id, user_id, role, created_at) VALUES ($1, $2, $3, $4);

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES ($1, $2, $3, $4);

-- name: GetSession :one
SELECT sqlc.embed(u), sqlc.embed(o), m.role
FROM sessions s
JOIN users u ON u.id = s.user_id
JOIN memberships m ON m.user_id = u.id
JOIN organizations o ON o.id = m.org_id
WHERE s.token_hash = sqlc.arg(token_hash) AND s.expires_at > sqlc.arg(now)
ORDER BY m.created_at
LIMIT 1;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = $1;

-- name: DeleteOldSessions :exec
DELETE FROM sessions WHERE expires_at <= sqlc.arg(now);
