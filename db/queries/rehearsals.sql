-- name: CreateRehearsal :exec
INSERT INTO rehearsals (
    id, name, status, schema_sql, migration_sql, postgres_version, table_rows, traffic_rate, one_transaction, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetRehearsal :one
SELECT * FROM rehearsals WHERE id = $1;

-- name: ListRehearsals :many
SELECT id, name, status, created_at
FROM rehearsals
WHERE id < sqlc.arg(before)
ORDER BY id DESC
LIMIT sqlc.arg(page_size);
