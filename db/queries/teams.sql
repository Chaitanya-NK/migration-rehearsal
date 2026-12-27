-- name: ListMembers :many
SELECT sqlc.embed(u), m.role, m.created_at AS joined_at, m.active_at,
       (SELECT count(*) FROM rehearsals r WHERE r.created_by = u.id AND r.org_id = m.org_id AND r.safer_of IS NULL) AS rehearsals
FROM memberships m JOIN users u ON u.id = m.user_id
WHERE m.org_id = $1
ORDER BY m.created_at, u.id;

-- name: ListTeams :many
SELECT sqlc.embed(o), m.role FROM memberships m JOIN organizations o ON o.id = m.org_id
WHERE m.user_id = $1
ORDER BY lower(o.name), o.id;

-- Everything that could take away the last owner waits here for its turn.
-- name: LockOrganization :one
SELECT id FROM organizations WHERE id = $1 FOR UPDATE;

-- name: GetRole :one
SELECT role FROM memberships WHERE org_id = $1 AND user_id = $2;

-- name: CountOwners :one
SELECT count(*) FROM memberships WHERE org_id = $1 AND role = 'owner';

-- name: SetRole :exec
UPDATE memberships SET role = $3 WHERE org_id = $1 AND user_id = $2;

-- name: DeleteMember :exec
DELETE FROM memberships WHERE org_id = $1 AND user_id = $2;

-- name: CreateInvitation :exec
INSERT INTO invitations (id, org_id, token_hash, role, login, email, created_by, created_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListInvitations :many
SELECT sqlc.embed(i), coalesce(u.name, '')::text AS invited_by
FROM invitations i LEFT JOIN users u ON u.id = i.created_by
WHERE i.org_id = sqlc.arg(org_id) AND i.expires_at > sqlc.arg(now)
ORDER BY i.id DESC;

-- name: FindInvitation :one
SELECT sqlc.embed(i), o.name AS organization, coalesce(u.name, '')::text AS invited_by
FROM invitations i JOIN organizations o ON o.id = i.org_id LEFT JOIN users u ON u.id = i.created_by
WHERE i.token_hash = sqlc.arg(token_hash) AND i.expires_at > sqlc.arg(now);

-- Two people with the same link must not both get in, so using it is one step.
-- name: UseInvitation :one
DELETE FROM invitations WHERE token_hash = sqlc.arg(token_hash) AND expires_at > sqlc.arg(now)
RETURNING org_id, role;

-- name: DeleteInvitation :execrows
DELETE FROM invitations WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id);

-- name: DeleteOldInvitations :exec
DELETE FROM invitations WHERE expires_at <= sqlc.arg(now);

-- name: SetSessionOrganization :execrows
UPDATE sessions s SET org_id = m.org_id FROM memberships m
WHERE s.token_hash = sqlc.arg(token_hash) AND m.user_id = s.user_id AND m.org_id = sqlc.arg(org_id);

-- name: GetTeamSettings :one
SELECT name, keep_months FROM organizations WHERE id = $1;

-- name: SetTeamSettings :exec
UPDATE organizations SET name = $2, keep_months = $3 WHERE id = $1;

-- Everything that belongs to the organization goes with it.
-- name: DeleteOrganization :execrows
DELETE FROM organizations WHERE id = $1;

-- A few at a time, so that nobody has to wait. A safer version goes with its original.
-- name: DeleteOldRehearsals :execrows
DELETE FROM rehearsals WHERE id IN (
    SELECT r.id FROM rehearsals r JOIN organizations o ON o.id = r.org_id
    WHERE r.safer_of IS NULL AND r.status NOT IN ('queued', 'running')
      AND r.created_at < sqlc.arg(now)::timestamptz - make_interval(months => o.keep_months)
    ORDER BY r.id LIMIT sqlc.arg(at_most)
);

-- name: CountInvitations :one
SELECT count(*) FROM invitations WHERE org_id = $1;
