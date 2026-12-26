// Command api serves the REST API.
package main

import (
	"context"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/buildinfo"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi"
)

func main() { lifecycle.Main(run) }

func run(ctx context.Context) error {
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
	closing := make(chan struct{})
	handler := httpapi.New(httpapi.Deps{
		Closing:  closing,
		Log:      log,
		Database: pool,
		System: app.SystemStatus{
			Database: pool, Heartbeats: postgres.NewHeartbeats(pool), Now: time.Now, Log: log,
			Version: buildinfo.Version, StaleAfter: cfg.WorkerStaleAfter, Timeout: 3 * time.Second,
		},
		Rehearsals: app.Rehearsals{
			Store: postgres.NewRehearsals(pool), Now: time.Now, CheckSQL: checkSQL,
			NewID: func() string { return uuid.Must(uuid.NewV7()).String() },
		},
	})
	// WriteTimeout stays unset, because a live stream can last for many minutes.
	srv := &http.Server{
		Addr: cfg.Addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 2 * time.Minute,
	}
	srv.RegisterOnShutdown(func() { close(closing) })
	return lifecycle.ServeHTTP(ctx, log, srv, cfg.ShutdownTimeout)
}
