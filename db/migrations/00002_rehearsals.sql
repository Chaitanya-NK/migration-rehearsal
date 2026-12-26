-- +goose Up
CREATE TABLE rehearsals (
    id               uuid        PRIMARY KEY,
    name             text        NOT NULL CHECK (name <> ''),
    status           text        NOT NULL CHECK (status IN ('queued', 'running', 'finished', 'failed', 'cancelled')),
    schema_sql       text        NOT NULL,
    migration_sql    text        NOT NULL,
    postgres_version integer     NOT NULL,
    table_rows       bigint      NOT NULL CHECK (table_rows > 0),
    traffic_rate     integer     NOT NULL CHECK (traffic_rate > 0),
    one_transaction  boolean     NOT NULL,
    created_at       timestamptz NOT NULL
);

COMMENT ON TABLE rehearsals IS 'One row per rehearsal that somebody asked for.';
COMMENT ON COLUMN rehearsals.id IS 'A UUIDv7, so sorting by id also sorts by time.';

-- +goose Down
DROP TABLE rehearsals;
