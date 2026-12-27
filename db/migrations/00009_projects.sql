-- +goose Up
CREATE TABLE projects (
    id               uuid        PRIMARY KEY,
    org_id           uuid        NOT NULL REFERENCES organizations (id) ON DELETE CASCADE,
    name             text        NOT NULL CHECK (name <> ''),
    postgres_version integer     NOT NULL,
    table_rows       bigint      NOT NULL,
    traffic_rate     integer     NOT NULL,
    one_transaction  boolean     NOT NULL,
    safer            boolean     NOT NULL,
    two_sizes        boolean     NOT NULL,
    created_by       uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at       timestamptz NOT NULL
);
CREATE UNIQUE INDEX projects_name_key ON projects (org_id, lower(name));
CREATE INDEX projects_created_by_idx ON projects (created_by);

COMMENT ON TABLE projects IS 'One for each production database. The settings are where a new rehearsal starts.';

CREATE TABLE project_schemas (
    id          uuid        PRIMARY KEY,
    project_id  uuid        NOT NULL REFERENCES projects (id) ON DELETE CASCADE,
    number      integer     NOT NULL,
    sql         text        NOT NULL,
    size        integer     NOT NULL,
    tables      integer     NOT NULL,
    checksum    bytea       NOT NULL,
    uploaded_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL,
    UNIQUE (project_id, number)
);
CREATE INDEX project_schemas_uploaded_by_idx ON project_schemas (uploaded_by);

COMMENT ON COLUMN project_schemas.number IS 'Counts up in each project. The highest one is in use.';

ALTER TABLE rehearsals ADD COLUMN project_id uuid REFERENCES projects (id) ON DELETE SET NULL;
CREATE INDEX rehearsals_project_id_idx ON rehearsals (project_id, id DESC) WHERE project_id IS NOT NULL;

-- +goose Down
ALTER TABLE rehearsals DROP COLUMN project_id;
DROP TABLE project_schemas, projects;
