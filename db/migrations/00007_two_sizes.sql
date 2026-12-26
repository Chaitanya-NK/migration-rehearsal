-- +goose Up
ALTER TABLE rehearsals ADD COLUMN two_sizes boolean NOT NULL DEFAULT false;

COMMENT ON COLUMN rehearsals.two_sizes IS 'Whether to run the migration with fewer rows too, to see how the times grow.';

-- +goose Down
ALTER TABLE rehearsals DROP COLUMN two_sizes;
