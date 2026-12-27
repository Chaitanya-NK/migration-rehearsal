-- It saves nothing if another worker has taken over the job.
-- name: AppendEvent :execrows
INSERT INTO rehearsal_events (rehearsal_id, at, stage, text, traffic)
SELECT j.rehearsal_id, sqlc.arg(at), sqlc.arg(stage), sqlc.arg(text), sqlc.narg(traffic)
FROM rehearsal_jobs j
WHERE j.rehearsal_id = sqlc.arg(id) AND j.leased_by = sqlc.arg(worker_id) AND j.attempts = sqlc.arg(attempt);

-- name: ListEvents :many
SELECT id, at, stage, text, traffic FROM rehearsal_events
WHERE rehearsal_id = sqlc.arg(rehearsal_id) AND id > sqlc.arg(after)
ORDER BY id;

-- name: GetRehearsalStatus :one
SELECT status FROM rehearsals WHERE id = sqlc.arg(id) AND org_id = sqlc.arg(org_id);
