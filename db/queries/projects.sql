-- name: CreateProject :exec
INSERT INTO projects (
    id, org_id, name, postgres_version, table_rows, traffic_rate, one_transaction, safer, two_sizes, created_by, created_at,
    risky_ms, dangerous_ms, slow_query_seconds, table_sizes
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15);

-- An ID of zeros means that there is no last rehearsal.
-- name: ListProjects :many
SELECT sqlc.embed(p), s.number, s.tables, s.size, s.created_at AS uploaded_at,
       (SELECT count(*) FROM rehearsals r WHERE r.project_id = p.id AND r.safer_of IS NULL) AS rehearsals,
       coalesce(last.id, '00000000-0000-0000-0000-000000000000')::uuid AS last_id,
       coalesce(last.name, '')::text AS last_name, coalesce(last.status, '')::text AS last_status,
       coalesce(last.verdict, '')::text AS last_verdict, coalesce(last.created_at, p.created_at)::timestamptz AS last_at
FROM projects p
JOIN LATERAL (SELECT * FROM project_schemas x WHERE x.project_id = p.id ORDER BY x.number DESC LIMIT 1) s ON true
LEFT JOIN LATERAL (SELECT * FROM rehearsals r WHERE r.project_id = p.id AND r.safer_of IS NULL ORDER BY r.id DESC LIMIT 1) last ON true
WHERE p.org_id = sqlc.arg(org_id)
ORDER BY last_at DESC, p.id DESC;

-- name: GetProject :one
SELECT * FROM projects WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id);

-- name: ListProjectSchemas :many
SELECT s.number, s.size, s.tables, s.created_at, coalesce(u.name, '')::text AS uploaded_by
FROM project_schemas s LEFT JOIN users u ON u.id = s.uploaded_by
WHERE s.project_id = $1
ORDER BY s.number DESC;

-- name: UpdateProject :execrows
UPDATE projects
SET name = $3, postgres_version = $4, table_rows = $5, traffic_rate = $6, one_transaction = $7, safer = $8, two_sizes = $9,
    risky_ms = $10, dangerous_ms = $11, slow_query_seconds = $12, table_sizes = $13
WHERE id = $1 AND org_id = $2;

-- The rehearsals stay, without a project.
-- name: DeleteProject :execrows
DELETE FROM projects WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id);

-- Two uploads at once must not get the same number.
-- name: LockProject :one
SELECT id FROM projects WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id) FOR UPDATE;

-- name: GetCurrentSchema :one
SELECT s.number, s.sql, s.checksum
FROM project_schemas s JOIN projects p ON p.id = s.project_id
WHERE p.id = sqlc.arg(id) AND p.org_id = sqlc.arg(org_id)
ORDER BY s.number DESC LIMIT 1;

-- name: AddProjectSchema :exec
INSERT INTO project_schemas (id, project_id, number, sql, size, tables, checksum, uploaded_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: DeleteOldSchemas :exec
DELETE FROM project_schemas WHERE project_id = sqlc.arg(project_id) AND number <= sqlc.arg(up_to)::int;
