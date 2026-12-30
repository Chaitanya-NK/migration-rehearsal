-- Every query that a person can reach takes an organization.
-- One statement saves the rehearsal and its job, so there is never one without the other.
-- name: CreateRehearsal :exec
WITH created AS (
    INSERT INTO rehearsals (
        id, name, status, schema_sql, migration_sql, postgres_version, table_rows, traffic_rate, one_transaction, created_at,
        safer, safer_of, two_sizes, org_id, created_by, project_id, risky_ms, dangerous_ms, slow_query_seconds,
        table_sizes
    ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
    RETURNING id
)
INSERT INTO rehearsal_jobs (rehearsal_id) SELECT id FROM created;

-- The latest safer version counts. An ID of zeros means that there is none.
-- name: GetRehearsal :one
SELECT sqlc.embed(r), coalesce(
    (SELECT s.id FROM rehearsals s WHERE s.safer_of = r.id ORDER BY s.id DESC LIMIT 1),
    '00000000-0000-0000-0000-000000000000'
)::uuid AS safer_id, coalesce(p.name, '')::text AS project,
    coalesce(pr.repository, '')::text AS repository, coalesce(pr.number, 0)::int AS pull_number, coalesce(pr.title, '')::text AS pull_title
FROM rehearsals r LEFT JOIN projects p ON p.id = r.project_id
LEFT JOIN LATERAL (SELECT * FROM pull_request_checks c WHERE c.rehearsal_id = coalesce(r.safer_of, r.id) ORDER BY c.id DESC LIMIT 1) pr ON true
WHERE r.id = sqlc.arg(id) AND r.org_id = sqlc.arg(org_id);

-- Safer versions are not in lists and numbers, because people find them at the original.
-- name: ListRehearsals :many
SELECT r.id, r.name, r.status, r.verdict, r.longest_wait_ms, r.created_at, r.started_at, r.finished_at,
       r.project_id, coalesce(p.name, '')::text AS project,
       coalesce(pr.repository, '')::text AS repository, coalesce(pr.number, 0)::int AS pull_number, coalesce(pr.title, '')::text AS pull_title
FROM rehearsals r LEFT JOIN projects p ON p.id = r.project_id
LEFT JOIN LATERAL (SELECT * FROM pull_request_checks c WHERE c.rehearsal_id = r.id ORDER BY c.id DESC LIMIT 1) pr ON true
WHERE r.org_id = sqlc.arg(org_id) AND r.id < sqlc.arg(before) AND r.safer_of IS NULL
  AND (sqlc.arg(verdict)::text = '' OR r.verdict = sqlc.arg(verdict)::text)
  AND (sqlc.narg(project_id)::uuid IS NULL OR r.project_id = sqlc.narg(project_id)::uuid)
  AND strpos(lower(r.name), lower(sqlc.arg(search)::text)) > 0 -- true for an empty search
ORDER BY r.id DESC
LIMIT sqlc.arg(page_size);

-- name: GetReport :one
SELECT p.report FROM rehearsal_reports p JOIN rehearsals r ON r.id = p.rehearsal_id
WHERE r.id = sqlc.arg(id) AND r.org_id = sqlc.arg(org_id);

-- name: GetStats :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE verdict = 'dangerous') AS dangerous,
       coalesce(max(longest_wait_ms), 0)::float8 AS longest_wait_ms,
       coalesce((array_agg(name ORDER BY longest_wait_ms DESC))[1], '')::text AS longest_wait_name,
       coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM finished_at - started_at))
           FILTER (WHERE status = 'finished'), 0)::float8 AS median_seconds
FROM rehearsals
WHERE org_id = sqlc.arg(org_id) AND created_at >= sqlc.arg(since) AND safer_of IS NULL;

-- One row for each day, also for the days without any. The last one is today.
-- name: CountPerDay :many
SELECT count(r.id)::int AS rehearsals
FROM generate_series(0, sqlc.arg(days)::int - 1) AS day
LEFT JOIN rehearsals r ON r.created_at >= sqlc.arg(since)::timestamptz + day * interval '1 day'
    AND r.created_at < sqlc.arg(since)::timestamptz + (day + 1) * interval '1 day' AND r.safer_of IS NULL AND r.org_id = sqlc.arg(org_id)
GROUP BY day
ORDER BY day;
