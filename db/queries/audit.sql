-- name: AddAuditEvent :exec
INSERT INTO audit_events (id, org_id, person, token, action, target, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: DeleteOldAuditEvents :exec
DELETE FROM audit_events WHERE created_at < sqlc.arg(before);

-- name: ListAuditEvents :many
SELECT * FROM audit_events
WHERE org_id = sqlc.arg(org_id) AND id < sqlc.arg(before)
  AND strpos(lower(person || ' ' || token || ' ' || action || ' ' || target), lower(sqlc.arg(search)::text)) > 0 -- true for an empty search
ORDER BY id DESC
LIMIT sqlc.arg(page_size);
