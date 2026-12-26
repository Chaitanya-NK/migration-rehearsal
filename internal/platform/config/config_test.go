package config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/config"
)

// clearEnv hides the developer's own settings, such as those loaded from .env.
// Setenv puts each one back when the test ends.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		"APP_ENV", "LOG_LEVEL", "DATABASE_URL", "API_ADDR", "SHUTDOWN_TIMEOUT",
		"WORKER_STALE_AFTER", "WORKER_ID", "WORKER_HEARTBEAT_INTERVAL",
	} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadUsesDefaults(t *testing.T) {
	clearEnv(t)
	t.Setenv("DATABASE_URL", "postgres://app:secret@localhost:5432/app")
	cfg, err := config.Load[config.API]()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" || cfg.Environment != "development" {
		t.Fatalf("unexpected defaults: addr=%q env=%q", cfg.Addr, cfg.Environment)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"missing database": {map[string]string{}, "DATABASE_URL"},
		"wrong scheme":     {map[string]string{"DATABASE_URL": "mysql://app:hunter2@db/app"}, "postgres://"},
		"unknown env":      {map[string]string{"DATABASE_URL": "postgres://db/app", "APP_ENV": "prod"}, "APP_ENV"},
		"zero timeout":     {map[string]string{"DATABASE_URL": "postgres://db/app", "SHUTDOWN_TIMEOUT": "0s"}, "SHUTDOWN_TIMEOUT"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := config.Load[config.API]()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load() error = %v, want it to mention %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatal("the error message leaked a password")
			}
		})
	}
}
