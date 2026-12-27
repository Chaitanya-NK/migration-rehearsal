-- name: AddEmail :exec
INSERT INTO emails (id, recipient, subject, body_text, body_html, send_at, created_at)
VALUES ($1, $2, $3, $4, $5, sqlc.arg(created_at), sqlc.arg(created_at));

-- Each attempt waits longer than the one before. If the worker crashes, the next one
-- tries again, so somebody may get the same email twice, but never none.
-- name: ClaimEmail :one
UPDATE emails SET attempts = attempts + 1, send_at = sqlc.arg(now)::timestamptz + (attempts + 1) * (attempts + 1) * interval '1 minute'
WHERE id = (SELECT e.id FROM emails e WHERE e.send_at <= sqlc.arg(now)::timestamptz ORDER BY e.send_at LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING *;

-- name: DeleteEmail :exec
DELETE FROM emails WHERE id = $1;

-- name: TakeNews :one
DELETE FROM rehearsal_news WHERE rehearsal_id = (SELECT n.rehearsal_id FROM rehearsal_news n LIMIT 1 FOR UPDATE SKIP LOCKED)
RETURNING rehearsal_id;

-- name: GetNews :one
SELECT r.id, r.name, r.status, r.verdict, r.problem, r.longest_wait_ms, r.created_by, o.name AS team,
       coalesce(p.name, '')::text AS project, coalesce(u.name, '')::text AS started_by, coalesce(rep.report, 'null')::jsonb AS report,
       coalesce(pr.repository, '')::text AS repository, coalesce(pr.number, 0)::int AS pull_number
FROM rehearsals r JOIN organizations o ON o.id = r.org_id
LEFT JOIN projects p ON p.id = r.project_id LEFT JOIN users u ON u.id = r.created_by LEFT JOIN rehearsal_reports rep ON rep.rehearsal_id = r.id
LEFT JOIN LATERAL (SELECT * FROM pull_request_checks c WHERE c.rehearsal_id = r.id ORDER BY c.id DESC LIMIT 1) pr ON true
WHERE r.id = $1;

-- Everybody gets at most one email about a rehearsal, whatever they have chosen.
-- name: ListNewsReaders :many
SELECT u.email FROM rehearsals r JOIN memberships m ON m.org_id = r.org_id JOIN users u ON u.id = m.user_id
WHERE r.id = $1 AND u.email <> '' AND (
    (r.verdict = 'dangerous' AND m.tell_dangerous)
    OR (r.status = 'failed' AND m.tell_failed)
    OR (r.created_by = u.id AND m.tell_mine)
)
ORDER BY u.id;

-- name: GetNotifications :one
SELECT u.email, m.tell_dangerous, m.tell_mine, m.tell_failed
FROM memberships m JOIN users u ON u.id = m.user_id WHERE m.org_id = $1 AND m.user_id = $2;

-- name: SetNotifications :exec
UPDATE memberships SET tell_dangerous = $3, tell_mine = $4, tell_failed = $5 WHERE org_id = $1 AND user_id = $2;
