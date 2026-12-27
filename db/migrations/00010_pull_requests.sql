-- +goose Up
CREATE TABLE project_repositories (
    project_id      uuid        PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    repository_id   bigint      NOT NULL,
    installation_id bigint      NOT NULL,
    name            text        NOT NULL,
    folder          text        NOT NULL,
    fail_dangerous  boolean     NOT NULL,
    connected_by    uuid        REFERENCES users (id) ON DELETE SET NULL,
    looked_at       timestamptz,
    problem         text        NOT NULL DEFAULT ''
);
CREATE INDEX project_repositories_connected_by_idx ON project_repositories (connected_by);

COMMENT ON TABLE project_repositories IS 'Where the migrations of a project are. A worker looks there for pull requests.';
COMMENT ON COLUMN project_repositories.problem IS 'Why the last look failed. Empty if it worked.';

-- A check keeps its own copy of the repository, so that it can still get its
-- result after somebody has disconnected the repository or deleted the project.
CREATE TABLE pull_request_checks (
    id              uuid        PRIMARY KEY,
    project_id      uuid        REFERENCES projects (id) ON DELETE SET NULL,
    repository_id   bigint      NOT NULL,
    installation_id bigint      NOT NULL,
    repository      text        NOT NULL,
    folder          text        NOT NULL,
    fail_dangerous  boolean     NOT NULL,
    name            text        NOT NULL,
    number          integer     NOT NULL,
    title           text        NOT NULL,
    head_sha        text        NOT NULL,
    files           jsonb       NOT NULL,
    problem         text        NOT NULL,
    rehearsal_id    uuid        REFERENCES rehearsals (id) ON DELETE CASCADE,
    github_id       bigint      NOT NULL DEFAULT 0,
    reported        text        NOT NULL DEFAULT '',
    report_at       timestamptz NOT NULL,
    created_at      timestamptz NOT NULL,
    UNIQUE (project_id, repository_id, folder, number, head_sha)
);
CREATE INDEX pull_request_checks_rehearsal_id_idx ON pull_request_checks (rehearsal_id);
CREATE INDEX pull_request_checks_created_at_idx ON pull_request_checks (created_at);

COMMENT ON TABLE pull_request_checks IS 'One for each commit at the end of a pull request that we have seen.';
COMMENT ON COLUMN pull_request_checks.rehearsal_id IS 'Missing if there is nothing to rehearse, or if there is a problem.';
COMMENT ON COLUMN pull_request_checks.reported IS 'What GitHub knows. We report again when the rehearsal has moved on.';

-- +goose Down
DROP TABLE pull_request_checks, project_repositories;
