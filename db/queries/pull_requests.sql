-- name: SetProjectRepository :execrows
INSERT INTO project_repositories (project_id, repository_id, installation_id, name, folder, fail_dangerous, connected_by)
SELECT p.id, sqlc.arg(repository_id), sqlc.arg(installation_id), sqlc.arg(name), sqlc.arg(folder), sqlc.arg(fail_dangerous), sqlc.narg(connected_by)::uuid
FROM projects p WHERE p.id = sqlc.arg(project_id) AND p.org_id = sqlc.arg(org_id)
ON CONFLICT (project_id) DO UPDATE
SET repository_id = excluded.repository_id, installation_id = excluded.installation_id, name = excluded.name, folder = excluded.folder,
    fail_dangerous = excluded.fail_dangerous, connected_by = excluded.connected_by, looked_at = NULL, problem = '';

-- name: GetProjectRepository :one
SELECT * FROM project_repositories WHERE project_id = $1;

-- name: DeleteProjectRepository :exec
DELETE FROM project_repositories r USING projects p
WHERE p.id = r.project_id AND p.id = sqlc.arg(project_id) AND p.org_id = sqlc.arg(org_id);

-- name: ClaimRepository :one
UPDATE project_repositories r SET looked_at = sqlc.arg(now)::timestamptz
FROM projects p
WHERE p.id = r.project_id AND r.project_id = (
    SELECT x.project_id FROM project_repositories x
    WHERE x.looked_at IS NULL OR x.looked_at <= sqlc.arg(before)::timestamptz
    ORDER BY x.looked_at NULLS FIRST LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING r.project_id, p.org_id;

-- name: SaveRepositoryProblem :exec
UPDATE project_repositories SET problem = sqlc.arg(problem)
WHERE project_id = sqlc.arg(project_id) AND repository_id = sqlc.arg(repository_id) AND problem <> sqlc.arg(problem);

-- name: ListLatestChecks :many
SELECT DISTINCT ON (number) number, head_sha, rehearsal_id
FROM pull_request_checks
WHERE project_id = sqlc.arg(project_id)::uuid AND repository_id = sqlc.arg(repository_id) AND folder = sqlc.arg(folder)
ORDER BY number, id DESC;

-- Somebody can also push an earlier commit again. It then becomes the latest one.
-- name: AddCheck :exec
INSERT INTO pull_request_checks (
    id, project_id, repository_id, installation_id, repository, folder, fail_dangerous, name, number, title, head_sha, files, problem,
    rehearsal_id, report_at, created_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, sqlc.arg(created_at), sqlc.arg(created_at))
ON CONFLICT (project_id, repository_id, folder, number, head_sha) DO UPDATE
SET id = excluded.id, files = excluded.files, problem = excluded.problem, rehearsal_id = excluded.rehearsal_id, title = excluded.title,
    fail_dangerous = excluded.fail_dangerous, name = excluded.name,
    github_id = 0, reported = '', report_at = excluded.report_at, created_at = excluded.created_at;

-- Takes a check that has news for GitHub. If the report fails, somebody tries again at
-- retry_at. The words for the news are the same as in pullrequest.State.
-- name: ClaimCheck :one
UPDATE pull_request_checks c SET report_at = sqlc.arg(retry_at)::timestamptz
WHERE c.id = (
    SELECT x.id
    FROM pull_request_checks x
    LEFT JOIN rehearsals r ON r.id = x.rehearsal_id
    LEFT JOIN LATERAL (SELECT s.status FROM rehearsals s WHERE s.safer_of = r.id ORDER BY s.id DESC LIMIT 1) safer ON true
    WHERE x.report_at <= sqlc.arg(now)::timestamptz AND x.created_at > sqlc.arg(since)::timestamptz
      AND x.reported <> coalesce(r.status, 'nothing')
          || CASE WHEN safer.status IN ('finished', 'failed', 'cancelled') THEN ', safer ' || safer.status ELSE '' END
    ORDER BY x.report_at LIMIT 1
    FOR UPDATE OF x SKIP LOCKED
)
RETURNING sqlc.embed(c), coalesce(
    (SELECT r.org_id FROM rehearsals r WHERE r.id = c.rehearsal_id), '00000000-0000-0000-0000-000000000000'
)::uuid AS org_id;

-- name: SaveCheckReported :exec
UPDATE pull_request_checks SET github_id = sqlc.arg(github_id), reported = sqlc.arg(reported), report_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);
