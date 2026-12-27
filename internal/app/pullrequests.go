package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/audit"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/pullrequest"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// ErrNoAccess is what a CodeHost returns when our app may not see something.
var ErrNoAccess = errors.New("the app has no access")

// CodeHost is GitHub, seen as our app.
type CodeHost interface {
	// InstallURL is the page where people choose what the app may see.
	InstallURL(ctx context.Context) (string, error)
	// Repositories returns everything that the app may see.
	Repositories(ctx context.Context) ([]project.Repository, error)
	// CanWrite reports whether somebody may change this repository.
	CanWrite(ctx context.Context, repo project.Repository, who account.Profile) (bool, error)
	// OpenPullRequests starts with the one that changed last. It may leave out old ones.
	OpenPullRequests(ctx context.Context, repo project.Repository) ([]pullrequest.PullRequest, error)
	// NewFiles returns the paths of the files that a pull request adds.
	NewFiles(ctx context.Context, repo project.Repository, number int) ([]string, error)
	// ReadFile returns at most limit bytes.
	ReadFile(ctx context.Context, repo project.Repository, path, commit string, limit int64) (string, error)
	// Report creates or changes a check, and returns its ID at GitHub.
	Report(ctx context.Context, check pullrequest.Check, result pullrequest.Result) (int64, error)
}

// Known is the latest check of a pull request.
type Known struct {
	HeadSHA     string
	RehearsalID string // empty if there was nothing to rehearse
}

// PullRequestStore keeps the connections to repositories, and the checks.
type PullRequestStore interface {
	// Connect replaces an earlier connection. It reports whether the project exists.
	Connect(ctx context.Context, orgID, projectID string, c project.Connection) (bool, error)
	Disconnect(ctx context.Context, orgID, projectID string) error
	// ClaimRepository takes the project whose repository nobody has looked at since
	// before, and marks it as looked at. It returns two empty IDs when there is none.
	ClaimRepository(ctx context.Context, now, before time.Time) (orgID, projectID string, err error)
	// SaveProblem is empty if the look worked.
	SaveProblem(ctx context.Context, projectID string, repositoryID int64, problem string) error
	// Known returns the latest check of each pull request, by its number.
	Known(ctx context.Context, projectID string, c project.Connection) (map[int]Known, error)
	// Add saves a check. If r is not nil, it also creates that rehearsal.
	Add(ctx context.Context, c pullrequest.Check, r *rehearsal.Rehearsal) error
	// ClaimCheck takes a check with news, or returns nil. Unless SaveReported follows,
	// somebody tries again at retryAt. Checks from before since are left alone.
	ClaimCheck(ctx context.Context, now, retryAt, since time.Time) (*pullrequest.Check, error)
	SaveReported(ctx context.Context, id string, gitHubID int64, state string, now time.Time) error
}

// Repositories connects projects to GitHub.
type Repositories struct {
	Host     CodeHost // nil if it is not set up
	Store    PullRequestStore
	Projects Projects
}

// Choice is what somebody can connect.
type Choice struct {
	Available    bool // false if the server has no key for GitHub
	InstallURL   string
	Repositories []project.Repository
}

// List returns the repositories that both the app and this person have access to.
func (s Repositories) List(ctx context.Context, who account.Identity) (Choice, error) {
	if s.Host == nil {
		return Choice{}, nil
	}
	if !who.CanRun() {
		return Choice{}, errCannotChange()
	}
	install, err := s.Host.InstallURL(ctx)
	if err != nil {
		return Choice{}, errGitHub(err)
	}
	all, err := s.Host.Repositories(ctx)
	if err != nil {
		return Choice{}, errGitHub(err)
	}
	// Otherwise somebody could read the migrations of a private repository through us.
	allowed, err := s.writable(ctx, all, who.User.Profile)
	if err != nil {
		return Choice{}, errGitHub(err)
	}
	return Choice{Available: true, InstallURL: install, Repositories: allowed}, nil
}

const questionsAtOnce = 8

func (s Repositories) writable(ctx context.Context, all []project.Repository, who account.Profile) ([]project.Repository, error) {
	if who.GitHubID == 0 { // the account for development, on somebody's own machine
		return all, nil
	}
	type answer struct {
		yes bool
		err error
	}
	answers, slots := make([]chan answer, len(all)), make(chan struct{}, questionsAtOnce)
	for i, repo := range all {
		answers[i] = make(chan answer, 1)
		go func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			yes, err := s.Host.CanWrite(ctx, repo, who)
			answers[i] <- answer{yes, err}
		}()
	}
	var out []project.Repository
	var errs []error
	for i, repo := range all {
		a := <-answers[i]
		errs = append(errs, a.err)
		if a.yes {
			out = append(out, repo)
		}
	}
	return out, errors.Join(errs...)
}

// Connect gives a project its repository, or changes the folder and the rule.
func (s Repositories) Connect(ctx context.Context, who account.Identity, projectID string, repositoryID int64, folder string, failDangerous bool) (project.Project, error) {
	clean, err := project.CleanFolder(folder)
	if err != nil {
		return project.Project{}, apperr.Wrap(err, apperr.KindInvalid, "invalid_folder", err.Error())
	}
	choice, err := s.List(ctx, who)
	if err != nil {
		return project.Project{}, err
	}
	if !choice.Available {
		return project.Project{}, apperr.New(apperr.KindConflict, "github_not_set_up", "This server has no key for GitHub yet.")
	}
	for _, repo := range choice.Repositories {
		if repo.ID != repositoryID {
			continue
		}
		c := project.Connection{Repository: repo, Folder: clean, FailDangerous: failDangerous, ConnectedBy: who.User.ID}
		if err := found(s.Store.Connect(ctx, who.Organization.ID, projectID, c)); err != nil {
			return project.Project{}, err
		}
		p, err := s.Projects.Get(ctx, who, projectID)
		if err == nil {
			s.Projects.Audit.Record(ctx, who, audit.ConnectedRepo, p.Name+": "+repo.Name)
		}
		return p, err
	}
	return project.Project{}, apperr.New(apperr.KindNotFound, "repository_not_found", "The app cannot see this repository, or you cannot change it.")
}

// Disconnect stops looking for pull requests. Doing it twice is harmless.
func (s Repositories) Disconnect(ctx context.Context, who account.Identity, projectID string) (project.Project, error) {
	if !who.CanRun() {
		return project.Project{}, errCannotChange()
	}
	p, err := s.Projects.Get(ctx, who, projectID)
	if err != nil || p.Repository == nil {
		return p, err
	}
	if err := s.Store.Disconnect(ctx, who.Organization.ID, projectID); err != nil {
		return project.Project{}, err
	}
	s.Projects.Audit.Record(ctx, who, audit.DisconnectedRepo, p.Name+": "+p.Repository.Name)
	p.Repository = nil
	return p, nil
}

func errGitHub(err error) error {
	return apperr.Wrap(err, apperr.KindUnavailable, "github_unavailable", "GitHub did not answer as expected. Try again in a minute.")
}

// PullRequests rehearses the migrations of pull requests. It asks GitHub for news,
// because GitHub cannot reach a server that runs on somebody's own machine.
type PullRequests struct {
	Host       CodeHost
	Store      PullRequestStore
	Projects   ProjectStore
	Rehearsals RehearsalStore
	CheckSQL   func(sql string) error // as in Rehearsals
	Now        Clock
	NewID      func() string
	Log        *slog.Logger
	Site       string        // the address of the console
	Every      time.Duration // how often to look at each repository
	Poll       time.Duration // how often to check whether there is something to do
}

const (
	retryReport = 30 * time.Second
	reportFor   = 7 * 24 * time.Hour // then we stop trying
)

// Run works until ctx ends.
func (s PullRequests) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		for _, step := range []func(context.Context) (bool, error){s.Look, s.Report} {
			for more := true; more && ctx.Err() == nil; {
				var err error
				if more, err = step(ctx); err != nil {
					if ctx.Err() == nil {
						s.Log.WarnContext(ctx, "pull requests", "error", err)
					}
					break
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.Poll):
		}
	}
	return nil
}

// Look looks for new commits in one repository. It reports whether there was one to
// look at.
func (s PullRequests) Look(ctx context.Context) (bool, error) {
	orgID, projectID, err := s.Store.ClaimRepository(ctx, s.Now(), s.Now().Add(-s.Every))
	if err != nil || projectID == "" {
		return false, err
	}
	p, err := s.Projects.Get(ctx, orgID, projectID)
	if err != nil || p == nil || p.Repository == nil { // somebody has just removed it
		return true, err
	}
	err = s.lookAt(ctx, *p)
	problem := ""
	switch {
	case ctx.Err() != nil:
		return true, err
	case errors.Is(err, ErrNoAccess):
		problem = "GitHub does not let the app read this repository or its pull requests. Check where the app is installed, and its permissions."
	case err != nil:
		problem = "The last look at GitHub did not work. We keep trying."
	}
	if err != nil { // the other repositories must still get their turn
		s.Log.WarnContext(ctx, "could not look for pull requests", "repository", p.Repository.Name, "error", err)
	}
	return true, s.Store.SaveProblem(ctx, projectID, p.Repository.ID, problem)
}

func (s PullRequests) lookAt(ctx context.Context, p project.Project) error {
	open, err := s.Host.OpenPullRequests(ctx, p.Repository.Repository)
	if err != nil {
		return err
	}
	known, err := s.Store.Known(ctx, p.ID, *p.Repository)
	if err != nil {
		return err
	}
	var errs []error
	for _, pr := range open {
		// Anybody can send a pull request from a fork, but not everybody may use our
		// machine.
		if pr.Fork || known[pr.Number].HeadSHA == pr.HeadSHA {
			continue
		}
		errs = append(errs, s.start(ctx, p, pr, known[pr.Number].RehearsalID))
	}
	return errors.Join(errs...)
}

// start creates the check for a new commit, and cancels the rehearsal of the one before.
func (s PullRequests) start(ctx context.Context, p project.Project, pr pullrequest.PullRequest, beforeID string) error {
	now := s.Now().UTC()
	check := pullrequest.Check{
		ID: s.NewID(), ProjectID: p.ID, Name: pullrequest.CheckName(p.Name), Number: pr.Number, Title: pr.Title, HeadSHA: pr.HeadSHA,
		Connection: *p.Repository, CreatedAt: now,
	}
	migration, err := s.read(ctx, p, pr)
	if err != nil {
		return err
	}
	check.Sections = migration.Sections

	var before *rehearsal.Rehearsal
	if beforeID != "" {
		if before, err = s.Rehearsals.Get(ctx, p.OrgID, beforeID); err != nil {
			return err
		}
	}
	var created *rehearsal.Rehearsal
	if len(migration.Sections) > 0 {
		schema, err := s.Projects.CurrentSchema(ctx, p.OrgID, p.ID)
		if err != nil {
			return err
		}
		spec := rehearsal.Spec{Name: migration.Name, SchemaSQL: schema, MigrationSQL: migration.SQL, Settings: p.Settings}
		if migration.NoTransaction {
			spec.Settings.OneTransaction = false
		}
		switch problem := s.problem(spec); {
		case problem != "":
			check.Problem = problem
		case before != nil && before.Spec == spec && before.Status != rehearsal.Failed && before.Status != rehearsal.Cancelled:
			check.RehearsalID, before = before.ID, nil // only something else has changed
		default:
			created = &rehearsal.Rehearsal{Spec: spec, ID: s.NewID(), OrgID: p.OrgID, ProjectID: p.ID, Status: rehearsal.Queued, CreatedAt: now}
			check.RehearsalID = created.ID
		}
	}
	if err := s.Store.Add(ctx, check, created); err != nil {
		return err
	}
	s.Log.InfoContext(ctx, "pull request has a new commit", "repository", p.Repository.Name, "number", pr.Number, "rehearsal_id", check.RehearsalID)
	if before == nil {
		return nil
	}
	_, err = s.Rehearsals.Cancel(ctx, p.OrgID, before.ID)
	if err == nil && before.SaferID != "" {
		_, err = s.Rehearsals.Cancel(ctx, p.OrgID, before.SaferID)
	}
	return err
}

// Reading one byte more than we accept shows that a file is too long.
const readLimit = 1<<20 + 1

func (s PullRequests) read(ctx context.Context, p project.Project, pr pullrequest.PullRequest) (pullrequest.Migration, error) {
	added, err := s.Host.NewFiles(ctx, p.Repository.Repository, pr.Number)
	if err != nil {
		return pullrequest.Migration{}, err
	}
	var files []pullrequest.File
	left := int64(readLimit)
	for _, path := range pullrequest.Migrations(added, p.Repository.Folder) {
		sql, err := s.Host.ReadFile(ctx, p.Repository.Repository, path, pr.HeadSHA, left)
		if err != nil {
			return pullrequest.Migration{}, err
		}
		files = append(files, pullrequest.File{Path: path, SQL: sql})
		if left -= int64(len(sql)); left <= 0 { // it is too long already
			break
		}
	}
	return pullrequest.Combine(files), nil
}

func (s PullRequests) problem(spec rehearsal.Spec) string {
	if !utf8.ValidString(spec.MigrationSQL) {
		return "The migration is not UTF-8 text."
	}
	if err := spec.Validate(); err != nil {
		return err.Error()
	}
	if err := s.CheckSQL(spec.MigrationSQL); err != nil {
		return "The migration cannot be read: " + err.Error()
	}
	return ""
}

// Report sends the news about one check to GitHub. It reports whether there was any.
func (s PullRequests) Report(ctx context.Context) (bool, error) {
	now := s.Now()
	check, err := s.Store.ClaimCheck(ctx, now, now.Add(retryReport), now.Add(-reportFor))
	if err != nil || check == nil {
		return false, err
	}
	var o pullrequest.Outcome
	if check.RehearsalID != "" {
		if o, err = s.outcome(ctx, check.OrgID, check.RehearsalID); err != nil {
			return true, err
		}
	}
	result := check.Describe(o, s.Site)
	if strings.HasPrefix(check.Reported, string(rehearsal.Finished)) {
		result.Remarks = nil // GitHub has them, and would show them twice
	}
	gitHubID, err := s.Host.Report(ctx, *check, result)
	if err != nil { // the other checks must still get their turn
		s.Log.WarnContext(ctx, "could not report to GitHub", "repository", check.Connection.Name, "number", check.Number, "error", err)
		return true, nil
	}
	return true, s.Store.SaveReported(ctx, check.ID, gitHubID, pullrequest.State(o.Rehearsal, o.Safer), s.Now())
}

func (s PullRequests) outcome(ctx context.Context, orgID, id string) (o pullrequest.Outcome, err error) {
	if o.Rehearsal, err = s.Rehearsals.Get(ctx, orgID, id); err != nil || o.Rehearsal == nil || o.Rehearsal.Status != rehearsal.Finished {
		return o, err
	}
	if o.Report, err = s.Rehearsals.Report(ctx, orgID, id); err != nil || o.Rehearsal.SaferID == "" {
		return o, err
	}
	if o.Safer, err = s.Rehearsals.Get(ctx, orgID, o.Rehearsal.SaferID); err != nil || o.Safer == nil || o.Safer.Status != rehearsal.Finished {
		return o, err
	}
	o.SaferReport, err = s.Rehearsals.Report(ctx, orgID, o.Safer.ID)
	return o, err
}
