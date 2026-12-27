package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// ListProjects implements GET /api/v1/projects.
func (s server) ListProjects(ctx context.Context, _ oas.ListProjectsRequestObject) (oas.ListProjectsResponseObject, error) {
	projects, err := s.deps.Projects.List(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	out := oas.ListProjects200JSONResponse{Items: make([]oas.ProjectSummary, 0, len(projects))}
	for _, p := range projects {
		item := oas.ProjectSummary{
			Id: uuid.MustParse(p.ID), Name: p.Name, CreatedAt: p.CreatedAt, Settings: toSettings(p.Settings),
			Schema: toSchema(p.Schemas[0]), Rehearsals: p.Rehearsals,
		}
		if last := p.Last; last != nil {
			item.Last = &oas.LastRehearsal{
				Id: uuid.MustParse(last.ID), Name: last.Name, Status: oas.RehearsalStatus(last.Status),
				Verdict: optional(oas.Verdict(last.Verdict)), CreatedAt: last.CreatedAt,
			}
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// CreateProject implements POST /api/v1/projects.
func (s server) CreateProject(ctx context.Context, req oas.CreateProjectRequestObject) (oas.CreateProjectResponseObject, error) {
	settings := rehearsal.DefaultSettings()
	changeSettings(req.Body.Settings)(&settings)
	p, err := s.deps.Projects.Create(ctx, who(ctx), req.Body.Name, req.Body.SchemaSql, settings)
	if err != nil {
		return nil, err
	}
	return oas.CreateProject201JSONResponse(toProject(p)), nil
}

// GetProject implements GET /api/v1/projects/{id}.
func (s server) GetProject(ctx context.Context, req oas.GetProjectRequestObject) (oas.GetProjectResponseObject, error) {
	p, err := s.deps.Projects.Get(ctx, who(ctx), req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.GetProject200JSONResponse(toProject(p)), nil
}

// UpdateProject implements PATCH /api/v1/projects/{id}.
func (s server) UpdateProject(ctx context.Context, req oas.UpdateProjectRequestObject) (oas.UpdateProjectResponseObject, error) {
	p, err := s.deps.Projects.Update(ctx, who(ctx), req.Id.String(), app.Change{Name: req.Body.Name, Settings: changeSettings(req.Body.Settings)})
	if err != nil {
		return nil, err
	}
	return oas.UpdateProject200JSONResponse(toProject(p)), nil
}

// DeleteProject implements DELETE /api/v1/projects/{id}.
func (s server) DeleteProject(ctx context.Context, req oas.DeleteProjectRequestObject) (oas.DeleteProjectResponseObject, error) {
	if err := s.deps.Projects.Delete(ctx, who(ctx), req.Id.String()); err != nil {
		return nil, err
	}
	return oas.DeleteProject204Response{}, nil
}

// UploadSchema implements POST /api/v1/projects/{id}/schemas.
func (s server) UploadSchema(ctx context.Context, req oas.UploadSchemaRequestObject) (oas.UploadSchemaResponseObject, error) {
	p, err := s.deps.Projects.AddSchema(ctx, who(ctx), req.Id.String(), req.Body.Sql)
	if err != nil {
		return nil, err
	}
	return oas.UploadSchema200JSONResponse(toProject(p)), nil
}

// ListRepositories implements GET /api/v1/repositories.
func (s server) ListRepositories(ctx context.Context, _ oas.ListRepositoriesRequestObject) (oas.ListRepositoriesResponseObject, error) {
	choice, err := s.deps.Repositories.List(ctx, who(ctx))
	if err != nil {
		return nil, err
	}
	out := oas.ListRepositories200JSONResponse{
		Available: choice.Available, InstallUrl: optional(choice.InstallURL), Repositories: make([]oas.Repository, 0, len(choice.Repositories)),
	}
	for _, r := range choice.Repositories {
		out.Repositories = append(out.Repositories, oas.Repository{Id: r.ID, Name: r.Name, Private: r.Private})
	}
	return out, nil
}

// ConnectRepository implements PUT /api/v1/projects/{id}/repository.
func (s server) ConnectRepository(ctx context.Context, req oas.ConnectRepositoryRequestObject) (oas.ConnectRepositoryResponseObject, error) {
	folder, failDangerous := "", true
	set(&folder, req.Body.Folder)
	set(&failDangerous, req.Body.FailDangerous)
	p, err := s.deps.Repositories.Connect(ctx, who(ctx), req.Id.String(), req.Body.RepositoryId, folder, failDangerous)
	if err != nil {
		return nil, err
	}
	return oas.ConnectRepository200JSONResponse(toProject(p)), nil
}

// DisconnectRepository implements DELETE /api/v1/projects/{id}/repository.
func (s server) DisconnectRepository(ctx context.Context, req oas.DisconnectRepositoryRequestObject) (oas.DisconnectRepositoryResponseObject, error) {
	p, err := s.deps.Repositories.Disconnect(ctx, who(ctx), req.Id.String())
	if err != nil {
		return nil, err
	}
	return oas.DisconnectRepository200JSONResponse(toProject(p)), nil
}

func toProject(p project.Project) oas.Project {
	out := oas.Project{
		Id: uuid.MustParse(p.ID), Name: p.Name, CreatedAt: p.CreatedAt, Settings: toSettings(p.Settings), Schemas: make([]oas.ProjectSchema, 0, len(p.Schemas)),
	}
	for _, s := range p.Schemas {
		out.Schemas = append(out.Schemas, toSchema(s))
	}
	if c := p.Repository; c != nil {
		out.Repository = &oas.Connection{
			Id: c.ID, Name: c.Name, Folder: c.Folder, FailDangerous: c.FailDangerous, LookedAt: c.LookedAt, Problem: optional(c.Problem),
		}
	}
	return out
}

func toSchema(s project.Schema) oas.ProjectSchema {
	return oas.ProjectSchema{Number: s.Number, Tables: s.Tables, Size: s.Size, UploadedBy: optional(s.UploadedBy), CreatedAt: s.CreatedAt}
}
