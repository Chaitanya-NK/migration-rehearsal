// Command worker runs rehearsals. For now it only reports that it is alive.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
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

	log.InfoContext(ctx, "worker started", "version", buildinfo.Version)
	defer log.InfoContext(ctx, "worker stopped")
	return app.Heartbeat{
		Store: postgres.NewHeartbeats(pool), Now: time.Now, Log: log,
		WorkerID: cfg.ID, Version: buildinfo.Version, Interval: cfg.HeartbeatInterval,
	}.Run(ctx)
}
