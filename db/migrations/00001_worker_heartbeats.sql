-- +goose Up
CREATE TABLE worker_heartbeats (
    worker_id    text        PRIMARY KEY CHECK (worker_id <> ''),
    version      text        NOT NULL,
    last_seen_at timestamptz NOT NULL
);

COMMENT ON TABLE worker_heartbeats IS 'One row per running worker, refreshed every few seconds.';

-- +goose Down
DROP TABLE worker_heartbeats;
