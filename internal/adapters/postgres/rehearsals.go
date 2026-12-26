package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Rehearsals implements app.RehearsalStore.
type Rehearsals struct{ q *dbgen.Queries }

// NewRehearsals returns a store that uses db, which may be a pool or a transaction.
func NewRehearsals(db dbgen.DBTX) Rehearsals { return Rehearsals{q: dbgen.New(db)} }

// Create saves a new rehearsal.
func (s Rehearsals) Create(ctx context.Context, r rehearsal.Rehearsal) error {
	id, err := uuid.Parse(r.ID)
	if err != nil {
		return fmt.Errorf("read rehearsal ID: %w", err)
	}
	var saferOf *uuid.UUID
	if r.SaferOf != "" {
		original, err := uuid.Parse(r.SaferOf)
		if err != nil {
			return fmt.Errorf("read the ID of the original: %w", err)
		}
		saferOf = &original
	}
	err = s.q.CreateRehearsal(ctx, dbgen.CreateRehearsalParams{
		ID: id, Name: r.Name, Status: string(r.Status), SchemaSql: r.SchemaSQL, MigrationSql: r.MigrationSQL,
		PostgresVersion: int32(r.Settings.PostgresVersion), //nolint:gosec // validated, so it is small
		TrafficRate:     int32(r.Settings.TrafficRate),     //nolint:gosec // validated, so it is small
		TableRows:       r.Settings.Rows, OneTransaction: r.Settings.OneTransaction, CreatedAt: r.CreatedAt,
		Safer: r.Settings.Safer, SaferOf: saferOf, TwoSizes: r.Settings.TwoSizes,
	})
	if err != nil {
		return fmt.Errorf("save rehearsal: %w", err)
	}
	return nil
}

// Get returns one rehearsal, or nil when there is none.
func (s Rehearsals) Get(ctx context.Context, id string) (*rehearsal.Rehearsal, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("read rehearsal ID: %w", err)
	}
	row, err := s.q.GetRehearsal(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read rehearsal: %w", err)
	}
	r := toRehearsal(row.Rehearsal)
	if row.SaferID != uuid.Nil {
		r.SaferID = row.SaferID.String()
	}
	return &r, nil
}

// List returns the newest rehearsals that match, without their SQL.
func (s Rehearsals) List(ctx context.Context, filter rehearsal.Filter, limit int) ([]rehearsal.Rehearsal, error) {
	key := uuid.Max
	if filter.Before != "" {
		var err error
		if key, err = uuid.Parse(filter.Before); err != nil {
			return nil, fmt.Errorf("read rehearsal ID: %w", err)
		}
	}
	rows, err := s.q.ListRehearsals(ctx, dbgen.ListRehearsalsParams{
		Before: key, Verdict: string(filter.Verdict), Search: filter.Search,
		PageSize: int32(limit), //nolint:gosec // the use case keeps it small
	})
	if err != nil {
		return nil, fmt.Errorf("list rehearsals: %w", err)
	}
	out := make([]rehearsal.Rehearsal, 0, len(rows))
	for _, row := range rows {
		out = append(out, rehearsal.Rehearsal{
			ID: row.ID.String(), Status: rehearsal.Status(row.Status), Verdict: rehearsal.Verdict(row.Verdict),
			LongestWaitMs: row.LongestWaitMs, CreatedAt: row.CreatedAt.UTC(), StartedAt: utc(row.StartedAt), FinishedAt: utc(row.FinishedAt),
			Spec: rehearsal.Spec{Name: row.Name},
		})
	}
	return out, nil
}

// Stats sums up a number of days.
func (s Rehearsals) Stats(ctx context.Context, since time.Time, days int) (rehearsal.Stats, error) {
	row, err := s.q.GetStats(ctx, since)
	if err != nil {
		return rehearsal.Stats{}, fmt.Errorf("read stats: %w", err)
	}
	perDay, err := s.q.CountPerDay(ctx, dbgen.CountPerDayParams{Since: since, Days: int32(days)}) //nolint:gosec // a small constant
	if err != nil {
		return rehearsal.Stats{}, fmt.Errorf("count rehearsals per day: %w", err)
	}
	out := rehearsal.Stats{
		Total: int(row.Total), Dangerous: int(row.Dangerous), LongestWaitMs: row.LongestWaitMs, LongestWaitName: row.LongestWaitName,
		MedianTime: time.Duration(row.MedianSeconds * float64(time.Second)), PerDay: make([]int, 0, len(perDay)),
	}
	for _, n := range perDay {
		out.PerDay = append(out.PerDay, int(n))
	}
	return out, nil
}

// Cancel ends a rehearsal that has a job, and reports whether it had one.
func (s Rehearsals) Cancel(ctx context.Context, id string) (bool, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return false, fmt.Errorf("read rehearsal ID: %w", err)
	}
	n, err := s.q.CancelRehearsal(ctx, key)
	if err != nil {
		return false, fmt.Errorf("cancel rehearsal: %w", err)
	}
	return n > 0, nil
}

// Report returns the report of a rehearsal, or nil when there is none.
func (s Rehearsals) Report(ctx context.Context, id string) (*rehearsal.Report, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("read rehearsal ID: %w", err)
	}
	document, err := s.q.GetReport(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read report: %w", err)
	}
	var out rehearsal.Report
	if err := json.Unmarshal(document, &out); err != nil {
		return nil, fmt.Errorf("understand report: %w", err)
	}
	return &out, nil
}

// Status returns only the status, or nothing when there is no such rehearsal.
func (s Rehearsals) Status(ctx context.Context, id string) (rehearsal.Status, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return "", fmt.Errorf("read rehearsal ID: %w", err)
	}
	status, err := s.q.GetRehearsalStatus(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read status: %w", err)
	}
	return rehearsal.Status(status), nil
}

// Events returns what happened after a given event.
func (s Rehearsals) Events(ctx context.Context, id string, after int64) ([]rehearsal.Event, error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, fmt.Errorf("read rehearsal ID: %w", err)
	}
	rows, err := s.q.ListEvents(ctx, dbgen.ListEventsParams{RehearsalID: key, After: after})
	if err != nil {
		return nil, fmt.Errorf("read events: %w", err)
	}
	out := make([]rehearsal.Event, 0, len(rows))
	for _, row := range rows {
		event := rehearsal.Event{ID: row.ID, At: row.At.UTC(), Stage: rehearsal.Stage(row.Stage), Text: row.Text}
		if row.Traffic != nil {
			if err := json.Unmarshal(row.Traffic, &event.Traffic); err != nil {
				return nil, fmt.Errorf("understand event %d: %w", row.ID, err)
			}
		}
		out = append(out, event)
	}
	return out, nil
}

func toRehearsal(row dbgen.Rehearsal) rehearsal.Rehearsal {
	saferOf := ""
	if row.SaferOf != nil {
		saferOf = row.SaferOf.String()
	}
	return rehearsal.Rehearsal{
		SaferOf: saferOf,
		ID:      row.ID.String(), Status: rehearsal.Status(row.Status), Verdict: rehearsal.Verdict(row.Verdict), Problem: row.Problem,
		LongestWaitMs: row.LongestWaitMs, CreatedAt: row.CreatedAt.UTC(), StartedAt: utc(row.StartedAt), FinishedAt: utc(row.FinishedAt),
		Spec: rehearsal.Spec{
			Name: row.Name, SchemaSQL: row.SchemaSql, MigrationSQL: row.MigrationSql,
			Settings: rehearsal.Settings{
				PostgresVersion: int(row.PostgresVersion), Rows: row.TableRows,
				TrafficRate: int(row.TrafficRate), OneTransaction: row.OneTransaction, Safer: row.Safer, TwoSizes: row.TwoSizes,
			},
		},
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
