-- +goose Up
ALTER TABLE rehearsals
    ADD COLUMN safer    boolean NOT NULL DEFAULT true,
    ADD COLUMN safer_of uuid REFERENCES rehearsals (id) ON DELETE CASCADE;

COMMENT ON COLUMN rehearsals.safer IS 'Whether to rehearse a safer version too, if this one is not safe.';
COMMENT ON COLUMN rehearsals.safer_of IS 'The original, if this is a safer version that we wrote ourselves.';

CREATE INDEX rehearsals_safer_of_idx ON rehearsals (safer_of) WHERE safer_of IS NOT NULL;

-- +goose Down
DELETE FROM rehearsals WHERE safer_of IS NOT NULL;
ALTER TABLE rehearsals DROP COLUMN safer_of, DROP COLUMN safer;
