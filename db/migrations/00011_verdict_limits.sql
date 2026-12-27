-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE rehearsals
    ADD COLUMN risky_ms integer NOT NULL DEFAULT 200,
    ADD COLUMN dangerous_ms integer NOT NULL DEFAULT 1000;
ALTER TABLE projects
    ADD COLUMN risky_ms integer NOT NULL DEFAULT 200,
    ADD COLUMN dangerous_ms integer NOT NULL DEFAULT 1000;

COMMENT ON COLUMN rehearsals.risky_ms IS 'A migration that makes others wait for this long is risky.';
COMMENT ON COLUMN rehearsals.dangerous_ms IS 'A migration that makes others wait for this long is dangerous.';

-- +goose Down
SET lock_timeout = '2s';
ALTER TABLE projects DROP COLUMN dangerous_ms, DROP COLUMN risky_ms;
ALTER TABLE rehearsals DROP COLUMN dangerous_ms, DROP COLUMN risky_ms;
