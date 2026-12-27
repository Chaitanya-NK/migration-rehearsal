-- Leases use the clock of the database, because the clocks of workers can differ.
-- SKIP LOCKED lets several workers ask at the same time without waiting for each other.

-- name: ClaimJob :one
WITH next AS (
    SELECT w.rehearsal_id FROM rehearsal_jobs w
    WHERE w.free_at <= now()
    ORDER BY w.rehearsal_id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE rehearsal_jobs j
    SET attempts = j.attempts + 1, leased_by = sqlc.arg(worker_id),
        free_at = now() + make_interval(secs => sqlc.arg(lease_seconds)::float8)
    FROM next WHERE j.rehearsal_id = next.rehearsal_id
    RETURNING j.rehearsal_id, j.attempts
), forgotten AS (
    -- The events of an earlier attempt would only confuse.
    DELETE FROM rehearsal_events e USING next WHERE e.rehearsal_id = next.rehearsal_id
)
UPDATE rehearsals r
SET status = 'running', started_at = now()
FROM claimed WHERE r.id = claimed.rehearsal_id
RETURNING sqlc.embed(r), claimed.attempts;

-- The next queries change nothing if another worker has taken over the job.

-- name: ExtendJob :execrows
UPDATE rehearsal_jobs j
SET free_at = now() + make_interval(secs => sqlc.arg(lease_seconds)::float8)
WHERE j.rehearsal_id = sqlc.arg(id) AND j.leased_by = sqlc.arg(worker_id) AND j.attempts = sqlc.arg(attempt);

-- name: ReleaseJob :execrows
WITH released AS (
    UPDATE rehearsal_jobs j
    SET leased_by = '', attempts = sqlc.arg(attempts_left_behind),
        free_at = now() + make_interval(secs => sqlc.arg(delay_seconds)::float8)
    WHERE j.rehearsal_id = sqlc.arg(id) AND j.leased_by = sqlc.arg(worker_id) AND j.attempts = sqlc.arg(attempt)
    RETURNING j.rehearsal_id
)
UPDATE rehearsals r SET status = 'queued', started_at = NULL FROM released WHERE r.id = released.rehearsal_id;

-- name: FinishJob :execrows
WITH done AS (
    DELETE FROM rehearsal_jobs j
    WHERE j.rehearsal_id = sqlc.arg(id) AND j.leased_by = sqlc.arg(worker_id) AND j.attempts = sqlc.arg(attempt)
    RETURNING j.rehearsal_id
), saved AS (
    INSERT INTO rehearsal_reports (rehearsal_id, report) SELECT done.rehearsal_id, sqlc.arg(report) FROM done
), news AS ( -- the original has the news about its safer version
    INSERT INTO rehearsal_news (rehearsal_id) SELECT done.rehearsal_id FROM done JOIN rehearsals o ON o.id = done.rehearsal_id WHERE o.safer_of IS NULL
)
UPDATE rehearsals r SET status = 'finished', finished_at = now(), verdict = sqlc.arg(verdict), longest_wait_ms = sqlc.arg(longest_wait_ms)
FROM done WHERE r.id = done.rehearsal_id;

-- name: FailJob :execrows
WITH done AS (
    DELETE FROM rehearsal_jobs j
    WHERE j.rehearsal_id = sqlc.arg(id) AND j.leased_by = sqlc.arg(worker_id) AND j.attempts = sqlc.arg(attempt)
    RETURNING j.rehearsal_id
), news AS (
    INSERT INTO rehearsal_news (rehearsal_id) SELECT done.rehearsal_id FROM done JOIN rehearsals o ON o.id = done.rehearsal_id WHERE o.safer_of IS NULL
)
UPDATE rehearsals r SET status = 'failed', finished_at = now(), problem = sqlc.arg(problem) FROM done WHERE r.id = done.rehearsal_id;

-- The worker that has the job notices that it is gone, and stops.
-- name: CancelRehearsal :execrows
WITH gone AS (
    DELETE FROM rehearsal_jobs j USING rehearsals o
    WHERE j.rehearsal_id = sqlc.arg(id) AND o.id = j.rehearsal_id AND o.org_id = sqlc.arg(org_id)
    RETURNING j.rehearsal_id
)
UPDATE rehearsals r SET status = 'cancelled', finished_at = now() FROM gone WHERE r.id = gone.rehearsal_id;

-- name: FreeJobsOfWorker :execrows
UPDATE rehearsal_jobs j SET free_at = now(), leased_by = '' WHERE j.leased_by = sqlc.arg(worker_id) AND j.leased_by <> '';
