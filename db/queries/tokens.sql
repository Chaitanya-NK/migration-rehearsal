-- name: CreateToken :exec
INSERT INTO api_tokens (id, org_id, user_id, name, token_hash, hint, can_run, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- Without a user, it lists the tokens of everybody. Those of people who have left do
-- not work, so they are not here.
-- name: ListTokens :many
SELECT sqlc.embed(t), u.name AS user_name
FROM api_tokens t JOIN users u ON u.id = t.user_id
JOIN memberships m ON m.org_id = t.org_id AND m.user_id = t.user_id
WHERE t.org_id = sqlc.arg(org_id) AND (sqlc.narg(user_id)::uuid IS NULL OR t.user_id = sqlc.narg(user_id)::uuid)
ORDER BY t.id DESC;

-- name: DeleteToken :one
DELETE FROM api_tokens WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id)
    AND (sqlc.narg(user_id)::uuid IS NULL OR user_id = sqlc.narg(user_id)::uuid)
RETURNING name;

-- The membership counts now, and not when the token was made.
-- name: FindToken :one
SELECT sqlc.embed(t), sqlc.embed(u), sqlc.embed(o), m.role
FROM api_tokens t JOIN users u ON u.id = t.user_id JOIN organizations o ON o.id = t.org_id
JOIN memberships m ON m.org_id = t.org_id AND m.user_id = t.user_id
WHERE t.token_hash = sqlc.arg(token_hash) AND t.expires_at > sqlc.arg(now);

-- name: SaveTokenUse :exec
UPDATE api_tokens SET used_at = sqlc.arg(now)::timestamptz WHERE id = sqlc.arg(id);
