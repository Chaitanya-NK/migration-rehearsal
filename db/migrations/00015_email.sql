-- +goose Up
SET lock_timeout = '2s';
ALTER TABLE memberships
    ADD COLUMN tell_dangerous boolean NOT NULL DEFAULT true,
    ADD COLUMN tell_mine boolean NOT NULL DEFAULT false,
    ADD COLUMN tell_failed boolean NOT NULL DEFAULT false;
ALTER TABLE invitations ADD COLUMN email text NOT NULL DEFAULT '';

COMMENT ON COLUMN memberships.tell_dangerous IS 'Send them an email when any rehearsal of the team is dangerous.';
COMMENT ON COLUMN memberships.tell_mine IS 'Send them an email when a rehearsal is over that they started.';
COMMENT ON COLUMN memberships.tell_failed IS 'Send them an email when any rehearsal of the team has no result.';
COMMENT ON COLUMN invitations.email IS 'Where we sent the link. Empty if the owner sent it.';

CREATE TABLE emails (
    id         uuid        PRIMARY KEY,
    recipient  text        NOT NULL,
    subject    text        NOT NULL,
    body_text  text        NOT NULL,
    body_html  text        NOT NULL,
    attempts   integer     NOT NULL DEFAULT 0,
    send_at    timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);
CREATE INDEX emails_send_at_idx ON emails (send_at);

COMMENT ON TABLE emails IS 'What a worker still has to send. It deletes them afterwards, because an invitation holds a secret.';

CREATE TABLE rehearsal_news (
    rehearsal_id uuid PRIMARY KEY REFERENCES rehearsals (id) ON DELETE CASCADE
);

COMMENT ON TABLE rehearsal_news IS 'Rehearsals that have just ended, and that nobody has heard about yet.';

-- +goose Down
SET lock_timeout = '2s';
DROP TABLE rehearsal_news, emails;
ALTER TABLE invitations DROP COLUMN email;
ALTER TABLE memberships DROP COLUMN tell_failed, DROP COLUMN tell_mine, DROP COLUMN tell_dangerous;
