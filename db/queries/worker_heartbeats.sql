-- name: RecordHeartbeat :exec
INSERT INTO worker_heartbeats (worker_id, version, last_seen_at)
VALUES ($1, $2, $3)
ON CONFLICT (worker_id) DO UPDATE
SET version = EXCLUDED.version, last_seen_at = EXCLUDED.last_seen_at;

-- name: LatestHeartbeat :one
SELECT worker_id, version, last_seen_at
FROM worker_heartbeats
ORDER BY last_seen_at DESC
LIMIT 1;

-- name: DeleteHeartbeatsBefore :execrows
DELETE FROM worker_heartbeats WHERE last_seen_at < $1;
