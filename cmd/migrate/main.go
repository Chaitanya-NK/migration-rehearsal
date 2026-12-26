// Command migrate brings the application's own database up to date.
package main

import (
	"context"
	"os"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/lifecycle"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
)

func main() { lifecycle.Main(run) }

func run(ctx context.Context) error {
	cfg, err := config.Load[config.Common]()
	if err != nil {
		return err
	}
	return postgres.Migrate(ctx, cfg.DatabaseURL, logging.New(os.Stdout, "migrate", cfg.Environment, cfg.LogLevel))
}
