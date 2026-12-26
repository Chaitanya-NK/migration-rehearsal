-- One statement saves the rehearsal and its job, so there is never one without the other.
-- name: CreateRehearsal :exec
WITH created AS (
    INSERT INTO rehearsals (
        id, name, status, schema_sql, migration_sql, postgres_version, table_rows, traffic_rate, one_transaction, created_at
    ) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
    RETURNING id
)
INSERT INTO rehearsal_jobs (rehearsal_id) SELECT id FROM created;

-- name: GetRehearsal :one
SELECT * FROM rehearsals WHERE id = $1;

-- name: ListRehearsals :many
SELECT id, name, status, verdict, created_at, started_at, finished_at
FROM rehearsals
WHERE id < sqlc.arg(before)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);

-- name: GetReport :one
SELECT report FROM rehearsal_reports WHERE rehearsal_id = $1;
