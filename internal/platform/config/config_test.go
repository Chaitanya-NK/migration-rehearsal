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
		"PUBLIC_URL", "GITHUB_CLIENT_ID", "GITHUB_CLIENT_SECRET", "SIGN_IN_ALLOWED",
		"GITHUB_PRIVATE_KEY", "GITHUB_EVERY", "EMAIL_FROM",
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

func TestSignInSettings(t *testing.T) {
	github := map[string]string{"GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": "s3cret", "SIGN_IN_ALLOWED": "asha,daniel"}
	cases := map[string]struct {
		set  map[string]string
		want string // empty if the settings are fine
	}{
		"development":      {nil, ""},
		"with GitHub":      {github, ""},
		"production":       {map[string]string{"APP_ENV": "production", "PUBLIC_URL": "https://r.example"}, ""},
		"nobody can enter": {map[string]string{"APP_ENV": "production", "PUBLIC_URL": "https://r.example", "GITHUB_CLIENT_ID": "", "GITHUB_CLIENT_SECRET": ""}, "GITHUB_CLIENT_ID"},
		"no HTTPS":         {map[string]string{"APP_ENV": "production", "PUBLIC_URL": "http://r.example"}, "https://"},
		"half":             {map[string]string{"GITHUB_CLIENT_SECRET": ""}, "set both"},
		"nobody invited":   {map[string]string{"SIGN_IN_ALLOWED": ""}, "SIGN_IN_ALLOWED"},
		"odd sender":       {map[string]string{"EMAIL_FROM": "Us <us@r.example>"}, "EMAIL_FROM"},
		"with a path":      {map[string]string{"PUBLIC_URL": "https://r.example/app"}, "PUBLIC_URL"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			clearEnv(t)
			t.Setenv("DATABASE_URL", "postgres://u:p@h/d")
			if name != "development" {
				for key, value := range github {
					t.Setenv(key, value)
				}
			}
			for key, value := range c.set {
				t.Setenv(key, value)
			}
			cfg, err := config.Load[config.API]()
			if (c.want == "") != (err == nil) || (err != nil && (!strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "s3cret"))) {
				t.Fatalf("Load() = %v, want %q", err, c.want)
			}
			if name == "production" && cfg.LocalAccount() {
				t.Error("the local account exists in production")
			}
		})
	}
}

func TestWorkerNeedsTheAppForItsKey(t *testing.T) {
	clearEnv(t)
	t.Setenv("DATABASE_URL", "postgres://u:p@h/d")
	t.Setenv("GITHUB_PRIVATE_KEY", "s3cret")
	if _, err := config.Load[config.Worker](); err == nil || !strings.Contains(err.Error(), "GITHUB_CLIENT_ID") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("a key without a client ID: %v", err)
	}
	t.Setenv("DATABASE_URL", "postgres://u:p@h/d") // Load removes the secrets
	t.Setenv("GITHUB_PRIVATE_KEY", "s3cret")
	t.Setenv("GITHUB_CLIENT_ID", "id")
	cfg, err := config.Load[config.Worker]()
	if err != nil || cfg.PrivateKey != "s3cret" || os.Getenv("GITHUB_PRIVATE_KEY") != "" {
		t.Errorf("Load() = %v", err)
	}
}
