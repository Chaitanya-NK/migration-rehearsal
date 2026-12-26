package postgres

import (
	"context"
	"errors"
	"fmt"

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
	err = s.q.CreateRehearsal(ctx, dbgen.CreateRehearsalParams{
		ID: id, Name: r.Name, Status: string(r.Status), SchemaSql: r.SchemaSQL, MigrationSql: r.MigrationSQL,
		PostgresVersion: int32(r.Settings.PostgresVersion), //nolint:gosec // validated, so it is small
		TrafficRate:     int32(r.Settings.TrafficRate),     //nolint:gosec // validated, so it is small
		TableRows:       r.Settings.Rows, OneTransaction: r.Settings.OneTransaction, CreatedAt: r.CreatedAt,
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
	return &rehearsal.Rehearsal{
		ID: row.ID.String(), Status: rehearsal.Status(row.Status), CreatedAt: row.CreatedAt.UTC(),
		Spec: rehearsal.Spec{
			Name: row.Name, SchemaSQL: row.SchemaSql, MigrationSQL: row.MigrationSql,
			Settings: rehearsal.Settings{
				PostgresVersion: int(row.PostgresVersion), Rows: row.TableRows,
				TrafficRate: int(row.TrafficRate), OneTransaction: row.OneTransaction,
			},
		},
	}, nil
}

// List returns the newest rehearsals that are older than before, without their SQL.
func (s Rehearsals) List(ctx context.Context, before string, limit int) ([]rehearsal.Rehearsal, error) {
	key := uuid.Max
	if before != "" {
		var err error
		if key, err = uuid.Parse(before); err != nil {
			return nil, fmt.Errorf("read rehearsal ID: %w", err)
		}
	}
	page := dbgen.ListRehearsalsParams{Before: key, PageSize: int32(limit)} //nolint:gosec // the use case keeps it small
	rows, err := s.q.ListRehearsals(ctx, page)
	if err != nil {
		return nil, fmt.Errorf("list rehearsals: %w", err)
	}
	out := make([]rehearsal.Rehearsal, 0, len(rows))
	for _, row := range rows {
		out = append(out, rehearsal.Rehearsal{
			ID: row.ID.String(), Status: rehearsal.Status(row.Status), CreatedAt: row.CreatedAt.UTC(),
			Spec: rehearsal.Spec{Name: row.Name},
		})
	}
	return out, nil
}
