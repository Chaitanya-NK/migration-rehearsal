// Command worker runs the rehearsals that are waiting. It needs Docker.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/rehearser"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
)

func main() { lifecycle.Main(run) }

func run(ctx context.Context) error {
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
	worker := app.Worker{
		Jobs: postgres.NewJobs(pool), Rehearser: rehearser.New(engine, cfg.ID), Log: log, ID: cfg.ID,
		Poll: 2 * time.Second, Lease: 30 * time.Second, Limit: 20 * time.Minute,
		Now: time.Now, NewID: func() string { return uuid.Must(uuid.NewV7()).String() },
	}
	beating := make(chan error, 1)
	go func() { beating <- heartbeat.Run(ctx) }()
	return errors.Join(worker.Run(ctx), <-beating)
}
