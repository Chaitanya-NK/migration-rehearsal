// Package config reads settings from environment variables and validates them at
// startup, so a bad value stops the service before it takes any traffic.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
)

// Common holds the settings that every service needs.
type Common struct {
	Environment string     `env:"APP_ENV" envDefault:"development"`
	LogLevel    slog.Level `env:"LOG_LEVEL" envDefault:"info"`
	DatabaseURL string     `env:"DATABASE_URL,required,notEmpty,unset"`
}

// API holds the settings for cmd/api.
type API struct {
	Common
	Addr             string        `env:"API_ADDR" envDefault:":8080"`
	ShutdownTimeout  time.Duration `env:"SHUTDOWN_TIMEOUT" envDefault:"15s"`
	WorkerStaleAfter time.Duration `env:"WORKER_STALE_AFTER" envDefault:"20s"`
	// PublicURL is the address that people type into their browser.
	PublicURL          string   `env:"PUBLIC_URL" envDefault:"http://localhost:5173"`
	GitHubClientID     string   `env:"GITHUB_CLIENT_ID"`
	GitHubClientSecret string   `env:"GITHUB_CLIENT_SECRET,unset"`
	SignInAllowed      []string `env:"SIGN_IN_ALLOWED"` // GitHub logins, or "*" for everybody
}

// HasGitHub reports whether people can sign in with GitHub.
func (c API) HasGitHub() bool { return c.GitHubClientID != "" }

// LocalAccount reports whether the account for development exists. It has no
// password, so it must never exist on a server that others can reach.
func (c API) LocalAccount() bool { return c.Environment == "development" }

// Secure reports whether the site uses HTTPS.
func (c API) Secure() bool { return strings.HasPrefix(c.PublicURL, "https://") }

// Worker holds the settings for cmd/worker.
type Worker struct {
	Common
	// ID must differ between workers, because a worker cleans up after an earlier
	// one with the same ID. The default is the name of the machine.
	ID                string        `env:"WORKER_ID"`
	HeartbeatInterval time.Duration `env:"WORKER_HEARTBEAT_INTERVAL" envDefault:"5s"`
}

type validator interface{ validate() error }

// Load fills T from the environment and validates it.
func Load[T any]() (T, error) {
	cfg, err := env.ParseAs[T]()
	if err != nil {
		return cfg, fmt.Errorf("read configuration: %w", err)
	}
	if v, ok := any(cfg).(validator); ok {
		if err := v.validate(); err != nil {
			return cfg, fmt.Errorf("invalid configuration: %w", err)
		}
	}
	return cfg, nil
}

func (c Common) validate() error {
	var errs []error
	switch c.Environment {
	case "development", "test", "production":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be development, test or production, not %q", c.Environment))
	}
	// The value itself stays out of the message, because it holds a password.
	if u, err := url.Parse(c.DatabaseURL); err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		errs = append(errs, errors.New("DATABASE_URL must be a postgres:// URL"))
	}
	return errors.Join(errs...)
}

func (c API) validate() error {
	return errors.Join(
		c.Common.validate(),
		c.validateSignIn(),
		positive("SHUTDOWN_TIMEOUT", c.ShutdownTimeout),
		positive("WORKER_STALE_AFTER", c.WorkerStaleAfter),
	)
}

func (c API) validateSignIn() error {
	var errs []error
	u, err := url.Parse(c.PublicURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || (u.Path != "" && u.Path != "/") {
		errs = append(errs, errors.New("PUBLIC_URL must look like https://rehearsal.example.com"))
	}
	if (c.GitHubClientID == "") != (c.GitHubClientSecret == "") {
		errs = append(errs, errors.New("set both GITHUB_CLIENT_ID and GITHUB_CLIENT_SECRET, or neither"))
	}
	if c.Environment == "production" {
		if !c.HasGitHub() {
			errs = append(errs, errors.New("GITHUB_CLIENT_ID must be set in production, or nobody can sign in"))
		}
		if !c.Secure() {
			errs = append(errs, errors.New("PUBLIC_URL must start with https:// in production"))
		}
	}
	if c.HasGitHub() && len(c.SignInAllowed) == 0 {
		errs = append(errs, errors.New("SIGN_IN_ALLOWED must list the GitHub logins that may sign in"))
	}
	return errors.Join(errs...)
}

func (c Worker) validate() error {
	return errors.Join(c.Common.validate(), positive("WORKER_HEARTBEAT_INTERVAL", c.HeartbeatInterval))
}

func positive(name string, d time.Duration) error {
	if d <= 0 {
		return fmt.Errorf("%s must be greater than zero", name)
	}
	return nil
}
