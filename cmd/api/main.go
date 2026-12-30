// Command api serves the REST API.
package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/aws"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/github"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/rewrite"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi"
)

func main() { lifecycle.Main(run) }

func run(ctx context.Context) error {
	if err := aws.LoadEnv(ctx); err != nil {
		return err
	}
	cfg, err := config.Load[config.API]()
	if err != nil {
		return err
	}
	log := logging.New(os.Stdout, "api", cfg.Environment, cfg.LogLevel)

	pool, err := postgres.Open(ctx, cfg.DatabaseURL, "rehearsal-api")
	if err != nil {
		return err
	}
	defer pool.Close()

	checkSQL := func(sql string) error { _, err := runner.Split(sql); return err }
	findHints := func(sql string, oneTransaction bool) []rehearsal.Hint {
		var out []rehearsal.Hint
		for _, h := range rewrite.Hints(sql, oneTransaction) {
			out = append(out, rehearsal.Hint{Note: rehearsal.Note{Line: h.Line, Text: h.Text}, Mistake: h.Mistake})
		}
		return out
	}
	closing := make(chan struct{})
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	projects := postgres.NewProjects(pool)
	audit := app.Audit{Store: postgres.NewAudit(pool), Now: time.Now, NewID: newID, Log: log}
	auth := httpapi.Auth{
		Tokens:   app.Tokens{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Audit: audit},
		Accounts: app.Accounts{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Allowed: cfg.SignInAllowed, Audit: audit},
		Local:    cfg.LocalAccount(), Secure: cfg.Secure(),
	}
	if cfg.HasGitHub() {
		auth.GitHub = github.NewSignIn(cfg.GitHubClientID, cfg.GitHubClientSecret, strings.TrimSuffix(cfg.PublicURL, "/")+"/api/v1/auth/github/callback")
	}
	projectService := app.Projects{Store: projects, Now: time.Now, NewID: newID, CountTables: seed.CountTables, Audit: audit}
	repositories := app.Repositories{Store: postgres.NewPullRequests(pool), Projects: projectService}
	if cfg.PrivateKey != "" {
		if repositories.Host, err = github.NewApp(cfg.GitHubClientID, cfg.PrivateKey); err != nil {
			return err
		}
	}
	handler := httpapi.New(httpapi.Deps{
		Auth:     auth,
		Closing:  closing,
		Log:      log,
		Database: pool,
		System: app.SystemStatus{
			Database: pool, Heartbeats: postgres.NewHeartbeats(pool), Now: time.Now, Log: log,
			Version: buildinfo.Version, Commit: buildinfo.Commit, Build: buildinfo.Build, BuiltAt: buildinfo.BuiltAt,
			StaleAfter: cfg.WorkerStaleAfter, Timeout: 3 * time.Second,
		},
		Rehearsals: app.Rehearsals{
			Store: postgres.NewRehearsals(pool), Now: time.Now, CheckSQL: checkSQL, FindHints: findHints,
			NewID: newID, Projects: projects, Audit: audit,
		},
		Projects:     projectService,
		Repositories: repositories,
		Teams:        app.Teams{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Site: cfg.PublicURL, Audit: audit, Mail: cfg.EmailFrom != ""},
		Audit:        audit,
	})
	// WriteTimeout stays unset, because a live stream can last for many minutes.
	srv := &http.Server{
		Addr: cfg.Addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	srv.RegisterOnShutdown(func() { close(closing) })
	return lifecycle.ServeHTTP(ctx, log, srv, cfg.ShutdownTimeout)
}
