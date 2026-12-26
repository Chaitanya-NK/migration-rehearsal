-- +goose Up
ALTER TABLE rehearsals
    ADD COLUMN started_at  timestamptz,
    ADD COLUMN finished_at timestamptz,
    ADD COLUMN verdict     text NOT NULL DEFAULT '' CHECK (verdict IN ('', 'safe', 'risky', 'dangerous')),
    ADD COLUMN problem     text NOT NULL DEFAULT '';

COMMENT ON COLUMN rehearsals.problem IS 'Why there is no report, in words for the user.';

CREATE TABLE rehearsal_jobs (
    rehearsal_id uuid    PRIMARY KEY REFERENCES rehearsals (id) ON DELETE CASCADE,
    attempts     integer NOT NULL DEFAULT 0,
    leased_by    text    NOT NULL DEFAULT '',
    free_at      timestamptz NOT NULL DEFAULT now()
);

COMMENT ON TABLE rehearsal_jobs IS 'The work that is left. A row disappears when its rehearsal is done.';
COMMENT ON COLUMN rehearsal_jobs.free_at IS 'A worker may take the job from this moment. The worker that has it keeps moving this forward.';

CREATE TABLE rehearsal_reports (
    rehearsal_id uuid  PRIMARY KEY REFERENCES rehearsals (id) ON DELETE CASCADE,
    report       jsonb NOT NULL
);

INSERT INTO rehearsal_jobs (rehearsal_id) SELECT id FROM rehearsals WHERE status = 'queued';

-- +goose Down
DROP TABLE rehearsal_reports;
DROP TABLE rehearsal_jobs;
ALTER TABLE rehearsals DROP COLUMN started_at, DROP COLUMN finished_at, DROP COLUMN verdict, DROP COLUMN problem;
