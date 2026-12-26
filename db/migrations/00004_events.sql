-- +goose Up
CREATE TABLE rehearsal_events (
    rehearsal_id uuid        NOT NULL REFERENCES rehearsals (id) ON DELETE CASCADE,
    id           bigint      GENERATED ALWAYS AS IDENTITY,
    at           timestamptz NOT NULL,
    stage        text        NOT NULL,
    text         text        NOT NULL,
    traffic      jsonb,
    PRIMARY KEY (rehearsal_id, id)
);

COMMENT ON TABLE rehearsal_events IS 'What happened during the latest attempt at a rehearsal, in order.';

-- +goose Down
DROP TABLE rehearsal_events;
