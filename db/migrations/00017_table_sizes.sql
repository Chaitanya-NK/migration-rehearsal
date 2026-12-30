-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE rehearsals ADD COLUMN table_sizes jsonb NOT NULL DEFAULT '{}';
ALTER TABLE projects ADD COLUMN table_sizes jsonb NOT NULL DEFAULT '{}';

COMMENT ON COLUMN rehearsals.table_sizes IS 'The rows of each table in production, by name. If it is not empty, table_rows is only the most that we create.';

-- +goose Down
SET lock_timeout = '2s';
ALTER TABLE projects DROP COLUMN table_sizes;
ALTER TABLE rehearsals DROP COLUMN table_sizes;
