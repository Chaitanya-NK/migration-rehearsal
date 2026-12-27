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
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/pullrequest"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// PullRequests implements app.PullRequestStore.
type PullRequests struct {
	db beginner
	q  *dbgen.Queries
}

// NewPullRequests returns a store that uses db.
func NewPullRequests(db beginner) PullRequests { return PullRequests{db: db, q: dbgen.New(db)} }

// Connect saves the repository of a project.
func (s PullRequests) Connect(ctx context.Context, orgID, projectID string, c project.Connection) (bool, error) {
	key, org, err := parseIDs(orgID, projectID)
	if err != nil {
		return false, err
	}
	by, err := optionalID(c.ConnectedBy)
	if err != nil {
		return false, err
	}
	n, err := s.q.SetProjectRepository(ctx, dbgen.SetProjectRepositoryParams{
		ProjectID: key, OrgID: org, RepositoryID: c.ID, InstallationID: c.InstallationID, Name: c.Name,
		Folder: c.Folder, FailDangerous: c.FailDangerous, ConnectedBy: by,
	})
	if err != nil {
		return false, fmt.Errorf("connect the repository: %w", err)
	}
	return n > 0, nil
}

// Disconnect removes the repository of a project. Its checks still get their results.
func (s PullRequests) Disconnect(ctx context.Context, orgID, projectID string) error {
	key, org, err := parseIDs(orgID, projectID)
	if err != nil {
		return err
	}
	if err := s.q.DeleteProjectRepository(ctx, dbgen.DeleteProjectRepositoryParams{ProjectID: key, OrgID: org}); err != nil {
		return fmt.Errorf("disconnect the repository: %w", err)
	}
	return nil
}

// ClaimRepository takes the repository that has waited the longest.
func (s PullRequests) ClaimRepository(ctx context.Context, now, before time.Time) (orgID, projectID string, err error) {
	row, err := s.q.ClaimRepository(ctx, dbgen.ClaimRepositoryParams{Now: now, Before: before})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("claim a repository: %w", err)
	}
	return row.OrgID.String(), row.ProjectID.String(), nil
}

// SaveProblem says how the last look went.
func (s PullRequests) SaveProblem(ctx context.Context, projectID string, repositoryID int64, problem string) error {
	key, err := uuid.Parse(projectID)
	if err != nil {
		return fmt.Errorf("read project ID: %w", err)
	}
	if err := s.q.SaveRepositoryProblem(ctx, dbgen.SaveRepositoryProblemParams{ProjectID: key, RepositoryID: repositoryID, Problem: problem}); err != nil {
		return fmt.Errorf("save the problem: %w", err)
	}
	return nil
}

// Known returns the latest check of each pull request.
func (s PullRequests) Known(ctx context.Context, projectID string, c project.Connection) (map[int]app.Known, error) {
	key, err := uuid.Parse(projectID)
	if err != nil {
		return nil, fmt.Errorf("read project ID: %w", err)
	}
	rows, err := s.q.ListLatestChecks(ctx, dbgen.ListLatestChecksParams{ProjectID: key, RepositoryID: c.ID, Folder: c.Folder})
	if err != nil {
		return nil, fmt.Errorf("list the checks: %w", err)
	}
	out := make(map[int]app.Known, len(rows))
	for _, row := range rows {
		out[int(row.Number)] = app.Known{HeadSHA: row.HeadSha, RehearsalID: idText(row.RehearsalID)}
	}
	return out, nil
}

// Add saves a check together with its rehearsal.
func (s PullRequests) Add(ctx context.Context, c pullrequest.Check, r *rehearsal.Rehearsal) error {
	id, projectID, err := parseIDs(c.ProjectID, c.ID)
	if err != nil {
		return err
	}
	rehearsalID, err := optionalID(c.RehearsalID)
	if err != nil {
		return err
	}
	files, err := json.Marshal(c.Sections)
	if err != nil {
		return fmt.Errorf("write the files: %w", err)
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		if r != nil {
			if err := NewRehearsals(tx).Create(ctx, *r); err != nil {
				return err
			}
		}
		err := s.q.WithTx(tx).AddCheck(ctx, dbgen.AddCheckParams{
			ID: id, ProjectID: &projectID, RepositoryID: c.Connection.ID, InstallationID: c.Connection.InstallationID,
			Repository: c.Connection.Name, Folder: c.Connection.Folder, FailDangerous: c.Connection.FailDangerous,
			Name: c.Name, Number: int32(c.Number), //nolint:gosec // GitHub counts pull requests from 1
			Title: c.Title, HeadSha: c.HeadSHA, Files: files, Problem: c.Problem, RehearsalID: rehearsalID, CreatedAt: c.CreatedAt,
		})
		if err != nil {
			return fmt.Errorf("save the check: %w", err)
		}
		return nil
	})
}

// ClaimCheck takes a check with news for GitHub.
func (s PullRequests) ClaimCheck(ctx context.Context, now, retryAt, since time.Time) (*pullrequest.Check, error) {
	row, err := s.q.ClaimCheck(ctx, dbgen.ClaimCheckParams{Now: now, RetryAt: retryAt, Since: since})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("claim a check: %w", err)
	}
	c := row.PullRequestCheck
	out := pullrequest.Check{
		ID: c.ID.String(), ProjectID: idText(c.ProjectID), Name: c.Name, Number: int(c.Number), Title: c.Title, HeadSHA: c.HeadSha,
		Problem: c.Problem, RehearsalID: idText(c.RehearsalID), OrgID: row.OrgID.String(), GitHubID: c.GithubID, Reported: c.Reported,
		CreatedAt: c.CreatedAt.UTC(),
		Connection: project.Connection{
			Repository: project.Repository{ID: c.RepositoryID, InstallationID: c.InstallationID, Name: c.Repository},
			Folder:     c.Folder, FailDangerous: c.FailDangerous,
		},
	}
	if err := json.Unmarshal(c.Files, &out.Sections); err != nil {
		return nil, fmt.Errorf("understand the files of check %s: %w", out.ID, err)
	}
	return &out, nil
}

// SaveReported remembers what GitHub knows now.
func (s PullRequests) SaveReported(ctx context.Context, id string, gitHubID int64, state string, now time.Time) error {
	key, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("read check ID: %w", err)
	}
	if err := s.q.SaveCheckReported(ctx, dbgen.SaveCheckReportedParams{ID: key, GithubID: gitHubID, Reported: state, Now: now}); err != nil {
		return fmt.Errorf("save what we reported: %w", err)
	}
	return nil
}
