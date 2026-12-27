package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// ErrProjectName is what a ProjectStore returns when the name is in use. Upper and
// lower case count as the same.
var ErrProjectName = apperr.New(apperr.KindConflict, "project_name_taken", "There is already a project with this name.")

// ProjectStore keeps projects and their schemas. Projects of other organizations
// do not exist for it.
type ProjectStore interface {
	// Create saves the project together with its first schema.
	Create(ctx context.Context, p project.Project, schema project.Upload) error
	// List starts with the project that was used last.
	List(ctx context.Context, orgID string) ([]project.Overview, error)
	// Get returns nil when there is no such project.
	Get(ctx context.Context, orgID, id string) (*project.Project, error)
	// Update saves the name and the settings, and reports whether the project exists.
	Update(ctx context.Context, p project.Project) (bool, error)
	Delete(ctx context.Context, orgID, id string) (bool, error)
	// AddSchema does nothing if the schema is the same as the one in use. It
	// reports whether the project exists.
	AddSchema(ctx context.Context, orgID, id string, schema project.Upload) (bool, error)
	// CurrentSchema returns the SQL of the schema in use, or nothing when there is
	// no such project.
	CurrentSchema(ctx context.Context, orgID, id string) (string, error)
}

// Projects creates and changes projects.
type Projects struct {
	Store ProjectStore
	Now   Clock
	NewID func() string
	Audit Audit
	// CountTables reads a schema. Its errors tell the user what to do.
	CountTables func(sql string) (int, error)
}

// Create saves a new project.
func (s Projects) Create(ctx context.Context, who account.Identity, name, schemaSQL string, settings rehearsal.Settings) (project.Project, error) {
	if !who.CanRun() {
		return project.Project{}, errCannotChange()
	}
	p := project.Project{
		ID: s.NewID(), OrgID: who.Organization.ID, Name: strings.TrimSpace(name), Settings: settings,
		CreatedBy: who.User.ID, CreatedAt: s.Now().UTC(),
	}
	if err := p.Validate(); err != nil {
		return project.Project{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_project", err.Error())
	}
	upload, err := s.upload(who, schemaSQL)
	if err != nil {
		return project.Project{}, err
	}
	if err := s.Store.Create(ctx, p, upload); err != nil {
		return project.Project{}, err
	}
	s.Audit.Record(ctx, who, audit.CreatedProject, p.Name)
	return s.Get(ctx, who, p.ID)
}

func (s Projects) upload(who account.Identity, sql string) (project.Upload, error) {
	if err := rehearsal.ValidateSchema(sql); err != nil {
		return project.Upload{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_schema", err.Error())
	}
	tables, err := s.CountTables(sql)
	if err != nil {
		return project.Upload{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_schema", err.Error())
	}
	return project.Upload{ID: s.NewID(), SQL: sql, Tables: tables, UserID: who.User.ID, CreatedAt: s.Now().UTC()}, nil
}

// List returns all projects of the organization.
func (s Projects) List(ctx context.Context, who account.Identity) ([]project.Overview, error) {
	return s.Store.List(ctx, who.Organization.ID)
}

// Get returns one project.
func (s Projects) Get(ctx context.Context, who account.Identity, id string) (project.Project, error) {
	p, err := s.Store.Get(ctx, who.Organization.ID, id)
	if err != nil {
		return project.Project{}, err
	}
	if p == nil {
		return project.Project{}, errNoProject()
	}
	return *p, nil
}

// Change is what somebody wants to be different. A nil field stays as it is.
type Change struct {
	Name *string
	// Settings gets the old settings, and changes them.
	Settings func(*rehearsal.Settings)
}

// Update changes the name or the test conditions.
func (s Projects) Update(ctx context.Context, who account.Identity, id string, change Change) (project.Project, error) {
	if !who.CanRun() {
		return project.Project{}, errCannotChange()
	}
	p, err := s.Get(ctx, who, id)
	if err != nil {
		return project.Project{}, err
	}
	before := p
	if change.Name != nil {
		p.Name = strings.TrimSpace(*change.Name)
	}
	if change.Settings != nil {
		change.Settings(&p.Settings)
	}
	if err := p.Validate(); err != nil {
		return project.Project{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_project", err.Error())
	}
	if err := found(s.Store.Update(ctx, p)); err != nil {
		return project.Project{}, err
	}
	if what := before.Changes(p); what != "" {
		s.Audit.Record(ctx, who, audit.ChangedProject, p.Name+": "+what)
	}
	return p, nil
}

// AddSchema uploads a newer schema.
func (s Projects) AddSchema(ctx context.Context, who account.Identity, id, sql string) (project.Project, error) {
	if !who.CanRun() {
		return project.Project{}, errCannotChange()
	}
	upload, err := s.upload(who, sql)
	if err != nil {
		return project.Project{}, err
	}
	before, err := s.Get(ctx, who, id)
	if err != nil {
		return project.Project{}, err
	}
	if err := found(s.Store.AddSchema(ctx, who.Organization.ID, id, upload)); err != nil {
		return project.Project{}, err
	}
	p, err := s.Get(ctx, who, id)
	if err == nil && len(p.Schemas) > 0 && p.Schemas[0].Number != before.Schemas[0].Number {
		s.Audit.Record(ctx, who, audit.UploadedSchema, fmt.Sprintf("%s, version %d", p.Name, p.Schemas[0].Number))
	}
	return p, err
}

// Delete removes a project and its schemas. The rehearsals stay.
func (s Projects) Delete(ctx context.Context, who account.Identity, id string) error {
	if who.Role != account.Owner {
		return apperr.New(apperr.KindForbidden, "not_owner", "Only an owner can delete a project.")
	}
	p, err := s.Get(ctx, who, id)
	if err != nil {
		return err
	}
	if err := found(s.Store.Delete(ctx, who.Organization.ID, id)); err != nil {
		return err
	}
	s.Audit.Record(ctx, who, audit.DeletedProject, p.Name)
	return nil
}

func found(ok bool, err error) error {
	if err == nil && !ok {
		return errNoProject()
	}
	return err
}

func errNoProject() error {
	return apperr.New(apperr.KindNotFound, "project_not_found", "There is no such project.")
}

func errCannotChange() error {
	return apperr.New(apperr.KindForbidden, "viewer", "You can look at projects, but not change them.")
}
