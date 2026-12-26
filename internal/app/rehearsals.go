package app

import (
	"context"
	"strings"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

const (
	defaultPage = 20
	maxPage     = 100
)

// Rehearsals creates and finds rehearsals.
type Rehearsals struct {
	Store RehearsalStore
	Now   Clock
	// NewID returns a UUIDv7. Later ones sort after earlier ones.
	NewID func() string
	// CheckSQL finds mistakes that need no database, such as a string that never ends.
	CheckSQL func(sql string) error
}

// Create saves a new rehearsal, which then waits for a worker.
func (s Rehearsals) Create(ctx context.Context, spec rehearsal.Spec) (rehearsal.Rehearsal, error) {
	spec.Name = strings.TrimSpace(spec.Name)
	if err := spec.Validate(); err != nil {
		return rehearsal.Rehearsal{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_rehearsal", err.Error())
	}
	if err := s.CheckSQL(spec.MigrationSQL); err != nil {
		return rehearsal.Rehearsal{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_migration", "The migration cannot be read: "+err.Error())
	}
	r := rehearsal.Rehearsal{Spec: spec, ID: s.NewID(), Status: rehearsal.Queued, CreatedAt: s.Now().UTC()}
	if err := s.Store.Create(ctx, r); err != nil {
		return rehearsal.Rehearsal{}, err
	}
	return r, nil
}

// Get returns one rehearsal.
func (s Rehearsals) Get(ctx context.Context, id string) (rehearsal.Rehearsal, error) {
	r, err := s.Store.Get(ctx, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	if r == nil {
		return rehearsal.Rehearsal{}, apperr.New(apperr.KindNotFound, "rehearsal_not_found", "There is no such rehearsal.")
	}
	return *r, nil
}

// Cancel stops a rehearsal that waits or runs. Cancelling twice is harmless.
func (s Rehearsals) Cancel(ctx context.Context, id string) (rehearsal.Rehearsal, error) {
	cancelled, err := s.Store.Cancel(ctx, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	r, err := s.Get(ctx, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	if !cancelled && r.Status != rehearsal.Cancelled {
		return rehearsal.Rehearsal{}, apperr.New(apperr.KindConflict, "rehearsal_over", "This rehearsal is already over.")
	}
	return r, nil
}

// Page is a part of a long list. Next is empty on the last page.
type Page struct {
	Items []rehearsal.Rehearsal
	Next  string
}

// List returns the newest rehearsals, or those older than before.
func (s Rehearsals) List(ctx context.Context, before string, limit int) (Page, error) {
	if limit < 1 {
		limit = defaultPage
	}
	limit = min(limit, maxPage)
	// Ask for one more than we need, to learn whether there is a next page.
	items, err := s.Store.List(ctx, before, limit+1)
	if err != nil {
		return Page{}, err
	}
	if len(items) <= limit {
		return Page{Items: items}, nil
	}
	return Page{Items: items[:limit], Next: items[limit-1].ID}, nil
}

// Report returns the report of a finished rehearsal.
func (s Rehearsals) Report(ctx context.Context, id string) (rehearsal.Report, error) {
	r, err := s.Store.Report(ctx, id)
	if err != nil {
		return rehearsal.Report{}, err
	}
	if r == nil {
		return rehearsal.Report{}, apperr.New(apperr.KindNotFound, "report_not_found", "There is no report. The rehearsal may still be running.")
	}
	return *r, nil
}
