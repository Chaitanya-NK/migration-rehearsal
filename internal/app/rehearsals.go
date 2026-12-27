package app

import (
	"context"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

const (
	defaultPage = 20
	maxPage     = 100
)

// Rehearsals creates and finds rehearsals.
type Rehearsals struct {
	Store    RehearsalStore
	Projects ProjectStore
	Now      Clock
	// NewID returns a UUIDv7. Later ones sort after earlier ones.
	NewID func() string
	Audit Audit
	// CheckSQL finds mistakes that need no database, such as a string that never ends.
	CheckSQL func(sql string) error
	// FindHints says what a migration may do. It needs no database either.
	FindHints func(sql string, oneTransaction bool) []rehearsal.Hint
}

// Hints helps somebody who is still writing. A migration that is too long gets
// none, because Create explains that.
func (s Rehearsals) Hints(migration string, oneTransaction bool) []rehearsal.Hint {
	if rehearsal.TooLong(migration) {
		return nil
	}
	return s.FindHints(migration, oneTransaction)
}

// Request is what somebody asks for. A project fills in whatever is missing.
type Request struct {
	ProjectID    string // empty for no project
	Name         string
	SchemaSQL    string // empty for the schema of the project
	MigrationSQL string
	// Settings gets those of the project, or else the defaults, and changes them. It
	// may be nil.
	Settings func(*rehearsal.Settings)
}

// Create saves a new rehearsal, which then waits for a worker.
func (s Rehearsals) Create(ctx context.Context, who account.Identity, in Request) (rehearsal.Rehearsal, error) {
	if !who.CanRun() {
		return rehearsal.Rehearsal{}, errOnlyLooking()
	}
	spec := rehearsal.Spec{
		Name: strings.TrimSpace(in.Name), SchemaSQL: in.SchemaSQL, MigrationSQL: in.MigrationSQL, Settings: rehearsal.DefaultSettings(),
	}
	project := ""
	if in.ProjectID != "" {
		p, err := s.Projects.Get(ctx, who.Organization.ID, in.ProjectID)
		if err != nil {
			return rehearsal.Rehearsal{}, err
		}
		if p == nil {
			return rehearsal.Rehearsal{}, errNoProject()
		}
		project, spec.Settings = p.Name, p.Settings
		if spec.SchemaSQL == "" {
			if spec.SchemaSQL, err = s.Projects.CurrentSchema(ctx, who.Organization.ID, in.ProjectID); err != nil {
				return rehearsal.Rehearsal{}, err
			}
		}
	}
	if in.Settings != nil {
		in.Settings(&spec.Settings)
	}
	if err := spec.Validate(); err != nil {
		return rehearsal.Rehearsal{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_rehearsal", err.Error())
	}
	if err := s.CheckSQL(spec.MigrationSQL); err != nil {
		return rehearsal.Rehearsal{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_migration", "The migration cannot be read: "+err.Error())
	}
	r := rehearsal.Rehearsal{
		Spec: spec, ID: s.NewID(), OrgID: who.Organization.ID, CreatedBy: who.User.ID,
		ProjectID: in.ProjectID, Project: project, Status: rehearsal.Queued, CreatedAt: s.Now().UTC(),
	}
	if err := s.Store.Create(ctx, r); err != nil {
		return rehearsal.Rehearsal{}, err
	}
	s.Audit.Record(ctx, who, audit.StartedRehearsal, r.Name)
	return r, nil
}

// Get returns one rehearsal.
func (s Rehearsals) Get(ctx context.Context, who account.Identity, id string) (rehearsal.Rehearsal, error) {
	r, err := s.Store.Get(ctx, who.Organization.ID, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	if r == nil {
		return rehearsal.Rehearsal{}, errNotFound()
	}
	return *r, nil
}

// Cancel stops a rehearsal that waits or runs. Cancelling twice is harmless.
func (s Rehearsals) Cancel(ctx context.Context, who account.Identity, id string) (rehearsal.Rehearsal, error) {
	if !who.CanRun() {
		return rehearsal.Rehearsal{}, errOnlyLooking()
	}
	cancelled, err := s.Store.Cancel(ctx, who.Organization.ID, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	r, err := s.Get(ctx, who, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	if !cancelled && r.Status != rehearsal.Cancelled {
		return rehearsal.Rehearsal{}, apperr.New(apperr.KindConflict, "rehearsal_over", "This rehearsal is already over.")
	}
	if cancelled {
		s.Audit.Record(ctx, who, audit.CancelledRehearsal, r.Name)
	}
	return r, nil
}

// CreateSafer rehearses the safer version of a rehearsal. Doing it twice is
// harmless, but one that failed or was cancelled gets another chance.
func (s Rehearsals) CreateSafer(ctx context.Context, who account.Identity, id string) (rehearsal.Rehearsal, error) {
	if !who.CanRun() {
		return rehearsal.Rehearsal{}, errOnlyLooking()
	}
	original, err := s.Get(ctx, who, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	if original.SaferID != "" {
		existing, err := s.Get(ctx, who, original.SaferID)
		if err != nil {
			return rehearsal.Rehearsal{}, err
		}
		if existing.Status != rehearsal.Failed && existing.Status != rehearsal.Cancelled {
			return existing, nil
		}
	}
	report, err := s.Report(ctx, who, id)
	if err != nil {
		return rehearsal.Rehearsal{}, err
	}
	safer := original.SaferVersion(report, s.NewID(), s.Now())
	if safer == nil {
		return rehearsal.Rehearsal{}, apperr.New(apperr.KindConflict, "no_safer_version", "There is no safer version of this migration.")
	}
	safer.CreatedBy = who.User.ID
	if err := s.Store.Create(ctx, *safer); err != nil {
		return rehearsal.Rehearsal{}, err
	}
	s.Audit.Record(ctx, who, audit.StartedRehearsal, "Safer version of "+safer.Name)
	return *safer, nil
}

// statsDays is how far back Stats looks.
const statsDays = 30

// Stats sums up the last 30 days, including today.
func (s Rehearsals) Stats(ctx context.Context, who account.Identity) (rehearsal.Stats, error) {
	today := s.Now().UTC().Truncate(24 * time.Hour)
	return s.Store.Stats(ctx, who.Organization.ID, today.AddDate(0, 0, 1-statsDays), statsDays)
}

// Page is a part of a long list. Next is empty on the last page.
type Page struct {
	Items []rehearsal.Rehearsal
	Next  string
}

// List returns the newest rehearsals that match.
func (s Rehearsals) List(ctx context.Context, who account.Identity, filter rehearsal.Filter, limit int) (Page, error) {
	if limit < 1 {
		limit = defaultPage
	}
	limit = min(limit, maxPage)
	// Ask for one more than we need, to learn whether there is a next page.
	items, err := s.Store.List(ctx, who.Organization.ID, filter, limit+1)
	if err != nil {
		return Page{}, err
	}
	if len(items) <= limit {
		return Page{Items: items}, nil
	}
	return Page{Items: items[:limit], Next: items[limit-1].ID}, nil
}

// Report returns the report of a finished rehearsal.
func (s Rehearsals) Report(ctx context.Context, who account.Identity, id string) (rehearsal.Report, error) {
	r, err := s.Store.Report(ctx, who.Organization.ID, id)
	if err != nil {
		return rehearsal.Report{}, err
	}
	if r == nil {
		return rehearsal.Report{}, apperr.New(apperr.KindNotFound, "report_not_found", "There is no report. The rehearsal may still be running.")
	}
	return *r, nil
}

// How often Watch looks for something new.
const watchEvery = 500 * time.Millisecond

// Watch sends every event with an ID above after, and goes on until the rehearsal
// is over. It then returns the final status. It calls send at least once per
// look, with no events if nothing is new, so the caller can show signs of life.
func (s Rehearsals) Watch(
	ctx context.Context, who account.Identity, id string, after int64, send func([]rehearsal.Event) error,
) (rehearsal.Status, error) {
	for {
		// Read the status first. If it says that all is over, no event can follow.
		status, err := s.Store.Status(ctx, who.Organization.ID, id)
		if err != nil {
			return "", err
		}
		if status == "" {
			return "", errNotFound()
		}
		events, err := s.Store.Events(ctx, id, after)
		if err != nil {
			return "", err
		}
		if err := send(events); err != nil {
			return "", err
		}
		if len(events) > 0 {
			after = events[len(events)-1].ID
		}
		if status.Over() {
			return status, nil
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err() //nolint:wrapcheck // the caller recognizes it
		case <-time.After(watchEvery):
		}
	}
}

func errOnlyLooking() error {
	return apperr.New(apperr.KindForbidden, "viewer", "You can look at rehearsals, but not start or stop them.")
}

func errNotFound() error {
	return apperr.New(apperr.KindNotFound, "rehearsal_not_found", "There is no such rehearsal.")
}
