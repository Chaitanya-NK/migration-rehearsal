-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE rehearsals ADD COLUMN slow_query_seconds integer NOT NULL DEFAULT 0;
ALTER TABLE projects ADD COLUMN slow_query_seconds integer NOT NULL DEFAULT 0;

COMMENT ON COLUMN rehearsals.slow_query_seconds IS 'How long somebody else runs a slow query when the migration starts. 0 means that nobody does.';

-- +goose Down
SET lock_timeout = '2s';
ALTER TABLE projects DROP COLUMN slow_query_seconds;
ALTER TABLE rehearsals DROP COLUMN slow_query_seconds;
