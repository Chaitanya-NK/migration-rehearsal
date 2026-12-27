package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
)

// Audit implements app.AuditStore.
type Audit struct{ q *dbgen.Queries }

// NewAudit returns a store that uses db.
func NewAudit(db dbgen.DBTX) Audit { return Audit{q: dbgen.New(db)} }

// Add saves an event, and forgets very old ones.
func (a Audit) Add(ctx context.Context, e audit.Event) error {
	id, org, err := parseIDs(e.OrgID, e.ID)
	if err != nil {
		return err
	}
	err = a.q.AddAuditEvent(ctx, dbgen.AddAuditEventParams{
		ID: id, OrgID: org, Person: e.Person, Token: e.Token, Action: string(e.Action), Target: e.Target, CreatedAt: e.At,
	})
	if err != nil {
		return fmt.Errorf("save the event: %w", err)
	}
	if err := a.q.DeleteOldAuditEvents(ctx, e.At.Add(-audit.KeepFor)); err != nil {
		return fmt.Errorf("delete old events: %w", err)
	}
	return nil
}

// Events returns the newest first.
func (a Audit) Events(ctx context.Context, orgID, before, search string, limit int) ([]audit.Event, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return nil, fmt.Errorf("read organization ID: %w", err)
	}
	key := uuid.Max
	if before != "" {
		if key, err = uuid.Parse(before); err != nil {
			return nil, fmt.Errorf("read event ID: %w", err)
		}
	}
	rows, err := a.q.ListAuditEvents(ctx, dbgen.ListAuditEventsParams{
		OrgID: org, Before: key, Search: search, PageSize: int32(limit), //nolint:gosec // the use case keeps it small
	})
	if err != nil {
		return nil, fmt.Errorf("list the events: %w", err)
	}
	out := make([]audit.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, audit.Event{
			ID: row.ID.String(), OrgID: row.OrgID.String(), Person: row.Person, Token: row.Token,
			Action: audit.Action(row.Action), Target: row.Target, At: row.CreatedAt.UTC(),
		})
	}
	return out, nil
}
