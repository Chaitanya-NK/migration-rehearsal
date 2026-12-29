// Command worker runs the rehearsals that are waiting. It needs Docker.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/aws"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/github"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/rehearser"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
)

func main() { lifecycle.Main(run) }

func run(ctx context.Context) error {
	if err := aws.LoadEnv(ctx); err != nil {
		return err
	}
	cfg, err := config.Load[config.Worker]()
	if err != nil {
		return err
	}
	if cfg.ID == "" {
		if cfg.ID, err = os.Hostname(); err != nil {
			return fmt.Errorf("choose a worker ID: %w", err)
		}
	}
	log := logging.New(os.Stdout, "worker", cfg.Environment, cfg.LogLevel).With("worker_id", cfg.ID)

	pool, err := postgres.Open(ctx, cfg.DatabaseURL, "rehearsal-worker")
	if err != nil {
		return err
	}
	defer pool.Close()

	engine, err := docker.NewEngine()
	if err != nil {
		return err
	}

	log.InfoContext(ctx, "worker started", "version", buildinfo.Version)
	defer log.InfoContext(ctx, "worker stopped")
	heartbeat := app.Heartbeat{
		Store: postgres.NewHeartbeats(pool), Now: time.Now, Log: log,
		WorkerID: cfg.ID, Version: buildinfo.Version, Interval: cfg.HeartbeatInterval,
	}
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	worker := app.Worker{
		Jobs: postgres.NewJobs(pool), Rehearser: rehearser.New(engine, cfg.ID, int64(cfg.SandboxMemoryMB)<<20), Log: log, ID: cfg.ID,
		Poll: 2 * time.Second, Lease: 30 * time.Second, Limit: 20 * time.Minute,
		Now: time.Now, NewID: newID,
	}
	cleaner := app.Cleaner{DeleteOld: postgres.NewRehearsals(pool).DeleteOld, Now: time.Now, Log: log, Every: time.Hour}
	post := app.Post{Store: postgres.NewMail(pool), Site: cfg.PublicURL, Now: time.Now, Log: log, Poll: 3 * time.Second}
	if cfg.EmailFrom != "" {
		post.Mailer = aws.NewMailer(aws.FromEnv(), cfg.EmailFrom)
	}
	background := []func(context.Context) error{heartbeat.Run, cleaner.Run, post.Run}
	if cfg.PrivateKey != "" {
		host, err := github.NewApp(cfg.GitHubClientID, cfg.PrivateKey)
		if err != nil {
			return err
		}
		background = append(background, app.PullRequests{
			Host: host, Store: postgres.NewPullRequests(pool), Projects: postgres.NewProjects(pool), Rehearsals: postgres.NewRehearsals(pool),
			CheckSQL: func(sql string) error { _, err := runner.Split(sql); return err },
			Now:      time.Now, NewID: newID, Log: log, Site: cfg.PublicURL, Every: cfg.GitHubEvery, Poll: 3 * time.Second,
		}.Run)
	}
	ended := make(chan error, len(background))
	for _, run := range background {
		go func() { ended <- run(ctx) }()
	}
	err = worker.Run(ctx)
	for range background {
		err = errors.Join(err, <-ended)
	}
	return err
}
