package postgres

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Projects implements app.ProjectStore.
type Projects struct {
	db beginner
	q  *dbgen.Queries
}

// NewProjects returns a store that uses db.
func NewProjects(db beginner) Projects { return Projects{db: db, q: dbgen.New(db)} }

// Create saves a project with its first schema.
func (s Projects) Create(ctx context.Context, p project.Project, schema project.Upload) error {
	id, org, err := parseIDs(p.OrgID, p.ID)
	if err != nil {
		return err
	}
	createdBy, err := optionalID(p.CreatedBy)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		q, set := s.q.WithTx(tx), p.Settings
		err := q.CreateProject(ctx, dbgen.CreateProjectParams{
			ID: id, OrgID: org, Name: p.Name, CreatedBy: createdBy, CreatedAt: p.CreatedAt,
			PostgresVersion: int32(set.PostgresVersion), //nolint:gosec // validated, so it is small
			TrafficRate:     int32(set.TrafficRate),     //nolint:gosec // validated, so it is small
			TableRows:       set.Rows, OneTransaction: set.OneTransaction, Safer: set.Safer, TwoSizes: set.TwoSizes,
			RiskyMs: int32(set.RiskyMs), DangerousMs: int32(set.DangerousMs), //nolint:gosec // validated, so they are small
			SlowQuerySeconds: int32(set.SlowQuerySeconds), //nolint:gosec // validated, so it is small
			TableSizes:       set.TableSizes.OrEmpty(),
		})
		if err != nil {
			return nameTaken("save the project", err)
		}
		return addSchema(ctx, q, id, 1, schema)
	})
}

func addSchema(ctx context.Context, q *dbgen.Queries, id uuid.UUID, number int32, schema project.Upload) error {
	key, err := uuid.Parse(schema.ID)
	if err != nil {
		return fmt.Errorf("read schema ID: %w", err)
	}
	uploadedBy, err := optionalID(schema.UserID)
	if err != nil {
		return err
	}
	err = q.AddProjectSchema(ctx, dbgen.AddProjectSchemaParams{
		ID: key, ProjectID: id, Number: number, Sql: schema.SQL, Checksum: schema.Checksum(), UploadedBy: uploadedBy, CreatedAt: schema.CreatedAt,
		Size: int32(len(schema.SQL)), Tables: int32(schema.Tables), //nolint:gosec // a schema has at most 20 MB
	})
	if err != nil {
		return fmt.Errorf("save the schema: %w", err)
	}
	return nil
}

// nameTaken recognizes the only unique rule that a user can break.
func nameTaken(doing string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "projects_name_key" {
		return app.ErrProjectName
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// List returns every project of an organization.
func (s Projects) List(ctx context.Context, orgID string) ([]project.Overview, error) {
	org, err := uuid.Parse(orgID)
	if err != nil {
		return nil, fmt.Errorf("read organization ID: %w", err)
	}
	rows, err := s.q.ListProjects(ctx, org)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	out := make([]project.Overview, 0, len(rows))
	for _, row := range rows {
		p := project.Overview{Project: toProject(row.Project), Rehearsals: int(row.Rehearsals)}
		p.Schemas = []project.Schema{{Number: int(row.Number), Tables: int(row.Tables), Size: int(row.Size), CreatedAt: row.UploadedAt.UTC()}}
		if row.LastID != uuid.Nil {
			p.Last = &rehearsal.Rehearsal{
				Spec: rehearsal.Spec{Name: row.LastName}, ID: row.LastID.String(),
				Status: rehearsal.Status(row.LastStatus), Verdict: rehearsal.Verdict(row.LastVerdict), CreatedAt: row.LastAt.UTC(),
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Get returns one project with its schemas, or nil.
func (s Projects) Get(ctx context.Context, orgID, id string) (*project.Project, error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return nil, err
	}
	row, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: key, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read project: %w", err)
	}
	schemas, err := s.q.ListProjectSchemas(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("list the schemas: %w", err)
	}
	p := toProject(row)
	for _, v := range schemas {
		p.Schemas = append(p.Schemas, project.Schema{
			Number: int(v.Number), Size: int(v.Size), Tables: int(v.Tables), UploadedBy: v.UploadedBy, CreatedAt: v.CreatedAt.UTC(),
		})
	}
	link, err := s.q.GetProjectRepository(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return &p, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the repository: %w", err)
	}
	p.Repository = &project.Connection{
		Repository: project.Repository{ID: link.RepositoryID, InstallationID: link.InstallationID, Name: link.Name},
		Folder:     link.Folder, FailDangerous: link.FailDangerous, ConnectedBy: idText(link.ConnectedBy), LookedAt: utc(link.LookedAt), Problem: link.Problem,
	}
	return &p, nil
}

// Update saves the name and the settings.
func (s Projects) Update(ctx context.Context, p project.Project) (bool, error) {
	id, org, err := parseIDs(p.OrgID, p.ID)
	if err != nil {
		return false, err
	}
	set := p.Settings
	n, err := s.q.UpdateProject(ctx, dbgen.UpdateProjectParams{
		ID: id, OrgID: org, Name: p.Name,
		PostgresVersion: int32(set.PostgresVersion), //nolint:gosec // validated, so it is small
		TrafficRate:     int32(set.TrafficRate),     //nolint:gosec // validated, so it is small
		TableRows:       set.Rows, OneTransaction: set.OneTransaction, Safer: set.Safer, TwoSizes: set.TwoSizes,
		RiskyMs: int32(set.RiskyMs), DangerousMs: int32(set.DangerousMs), //nolint:gosec // validated, so they are small
		SlowQuerySeconds: int32(set.SlowQuerySeconds), //nolint:gosec // validated, so it is small
		TableSizes:       set.TableSizes.OrEmpty(),
	})
	if err != nil {
		return false, nameTaken("change the project", err)
	}
	return n > 0, nil
}

// Delete removes a project and its schemas.
func (s Projects) Delete(ctx context.Context, orgID, id string) (bool, error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return false, err
	}
	n, err := s.q.DeleteProject(ctx, dbgen.DeleteProjectParams{ID: key, OrgID: org})
	if err != nil {
		return false, fmt.Errorf("delete the project: %w", err)
	}
	return n > 0, nil
}

// AddSchema adds a newer schema, and forgets the oldest ones.
func (s Projects) AddSchema(ctx context.Context, orgID, id string, schema project.Upload) (exists bool, err error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return false, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		_, err := q.LockProject(ctx, dbgen.LockProjectParams{ID: key, OrgID: org})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock the project: %w", err)
		}
		exists = true
		current, err := q.GetCurrentSchema(ctx, dbgen.GetCurrentSchemaParams{ID: key, OrgID: org})
		if err != nil {
			return fmt.Errorf("read the schema in use: %w", err)
		}
		if bytes.Equal(current.Checksum, schema.Checksum()) {
			return nil
		}
		if err := addSchema(ctx, q, key, current.Number+1, schema); err != nil {
			return err
		}
		if err := q.DeleteOldSchemas(ctx, dbgen.DeleteOldSchemasParams{ProjectID: key, UpTo: current.Number + 1 - project.KeepSchemas}); err != nil {
			return fmt.Errorf("delete old schemas: %w", err)
		}
		return nil
	})
	return exists, err //nolint:wrapcheck // the errors inside say what happened
}

// CurrentSchema returns the SQL of the schema in use.
func (s Projects) CurrentSchema(ctx context.Context, orgID, id string) (string, error) {
	key, org, err := parseIDs(orgID, id)
	if err != nil {
		return "", err
	}
	row, err := s.q.GetCurrentSchema(ctx, dbgen.GetCurrentSchemaParams{ID: key, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the schema in use: %w", err)
	}
	return row.Sql, nil
}

func toProject(row dbgen.Project) project.Project {
	return project.Project{
		ID: row.ID.String(), OrgID: row.OrgID.String(), Name: row.Name, CreatedBy: idText(row.CreatedBy), CreatedAt: row.CreatedAt.UTC(),
		Settings: rehearsal.Settings{
			PostgresVersion: int(row.PostgresVersion), Rows: row.TableRows, TrafficRate: int(row.TrafficRate),
			OneTransaction: row.OneTransaction, Safer: row.Safer, TwoSizes: row.TwoSizes,
			RiskyMs: int(row.RiskyMs), DangerousMs: int(row.DangerousMs), SlowQuerySeconds: int(row.SlowQuerySeconds), TableSizes: row.TableSizes,
		},
	}
}
