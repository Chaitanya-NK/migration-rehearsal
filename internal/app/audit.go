package app

import (
	"context"
	"log/slog"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// AuditStore keeps the audit log.
type AuditStore interface {
	// Add also forgets what is older than audit.KeepFor.
	Add(ctx context.Context, e audit.Event) error
	// Events returns the newest first, and only those before an ID, if there is one.
	Events(ctx context.Context, orgID, before, search string, limit int) ([]audit.Event, error)
}

// Audit writes and reads the audit log.
type Audit struct {
	Store AuditStore
	Now   Clock
	NewID func() string // as in Rehearsals
	Log   *slog.Logger
}

// Record is called after something has worked. The change is done by then, so a
// problem here only goes to our own log.
func (a Audit) Record(ctx context.Context, who account.Identity, action audit.Action, target string) {
	if a.Store == nil { // tests of other things do not need it
		return
	}
	err := a.Store.Add(context.WithoutCancel(ctx), audit.Event{
		ID: a.NewID(), OrgID: who.Organization.ID, Person: who.User.DisplayName(), Token: who.Token, Action: action, Target: target, At: a.Now().UTC(),
	})
	if err != nil {
		a.Log.ErrorContext(ctx, "could not write the audit log", "action", action, "target", target, "user_id", who.User.ID, "error", err)
	}
}

// AuditPage is a part of the log. Next is empty on the last page.
type AuditPage struct {
	Items []audit.Event
	Next  string
}

// List returns the log to an owner.
func (a Audit) List(ctx context.Context, who account.Identity, before, search string, limit int) (AuditPage, error) {
	if !who.Owns() {
		return AuditPage{}, apperr.New(apperr.KindForbidden, "not_owner", "Only an owner can read the audit log.")
	}
	if limit < 1 {
		limit = defaultPage
	}
	limit = min(limit, maxPage)
	items, err := a.Store.Events(ctx, who.Organization.ID, before, search, limit+1)
	if err != nil {
		return AuditPage{}, err
	}
	if len(items) <= limit {
		return AuditPage{Items: items}, nil
	}
	return AuditPage{Items: items[:limit], Next: items[limit-1].ID}, nil
}
