-- +goose Up
ALTER TABLE rehearsals ADD COLUMN longest_wait_ms double precision NOT NULL DEFAULT 0;

COMMENT ON COLUMN rehearsals.longest_wait_ms IS 'The slowest request during the migration, copied from the report so that lists are quick.';

UPDATE rehearsals r
SET longest_wait_ms = coalesce((
    SELECT max((q ->> 'slowestMs')::double precision) FROM jsonb_array_elements(p.report -> 'requests') q
), 0)
FROM rehearsal_reports p WHERE p.rehearsal_id = r.id;

-- +goose Down
ALTER TABLE rehearsals DROP COLUMN longest_wait_ms;
