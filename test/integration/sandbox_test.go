package integration

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
)

func newEngine(t *testing.T) *docker.Engine {
	t.Helper()
	engine, err := docker.NewEngine()
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.Ping(t.Context()); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("Docker must work in CI: %v", err)
		}
		t.Skipf("Docker is not available: %v", err)
	}
	return engine
}

func startSandbox(t *testing.T, opts docker.Options) *docker.Sandbox {
	t.Helper()
	// The first run may need to download the image.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	sandbox, err := docker.Start(ctx, newEngine(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sandbox.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return sandbox
}

func connect(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

// socketFolder is the private folder that Close must delete.
func socketFolder(t *testing.T, s *docker.Sandbox) string {
	t.Helper()
	u, err := url.Parse(s.AdminURL)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(u.Query().Get("host"))
}

func gone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func TestSandboxIsIsolated(t *testing.T) {
	sandbox := startSandbox(t, docker.DefaultOptions())
	ctx := t.Context()

	admin := connect(t, sandbox.AdminURL)
	if _, err := admin.Exec(ctx, "CREATE TEMP TABLE net (name text); COPY net FROM PROGRAM 'ls /sys/class/net'"); err != nil {
		t.Fatal(err)
	}
	var networks string
	if err := admin.QueryRow(ctx, "SELECT string_agg(name, ',') FROM net").Scan(&networks); err != nil {
		t.Fatal(err)
	}
	if networks != "lo" {
		t.Errorf("networks = %q, want only the internal one, lo", networks)
	}

	migrator := connect(t, sandbox.MigratorURL)
	if _, err := migrator.Exec(ctx, "CREATE TABLE orders (id bigint PRIMARY KEY)"); err != nil {
		t.Errorf("a normal migration must work: %v", err)
	}
	for _, sql := range []string{
		"COPY orders TO PROGRAM 'cat > /tmp/stolen'",
		"SELECT pg_read_file('/etc/passwd')",
		"ALTER ROLE migrator SUPERUSER",
	} {
		_, err := migrator.Exec(ctx, sql)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: got %v, want permission denied", sql, err)
		}
	}
}

func TestSandboxCloseRemovesEverything(t *testing.T) {
	sandbox := startSandbox(t, docker.DefaultOptions())
	folder := socketFolder(t, sandbox)
	for range 2 { // the second call must be harmless
		if err := sandbox.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if !gone(folder) {
		t.Errorf("%s is still there", folder)
	}
	if conn, err := pgx.Connect(t.Context(), sandbox.AdminURL); err == nil {
		_ = conn.Close(t.Context())
		t.Error("the sandbox still answers")
	}
}

// Nobody calls Close here, as if our program had crashed.
func TestSandboxStopsByItself(t *testing.T) {
	opts := docker.DefaultOptions()
	opts.MaxLifetime = 8 * time.Second
	sandbox := startSandbox(t, opts)
	conn := connect(t, sandbox.AdminURL)

	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	if _, err := conn.Exec(ctx, "SELECT pg_sleep(60)"); err == nil || ctx.Err() != nil {
		t.Fatalf("the sandbox outlived its limit: %v", err)
	}
}

func TestSandboxStartCanBeCancelled(t *testing.T) {
	engine := newEngine(t)
	startSandbox(t, docker.DefaultOptions()) // makes sure the image is there
	t.Setenv("TMPDIR", t.TempDir())

	ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
	defer cancel()
	if _, err := docker.Start(ctx, engine, docker.DefaultOptions()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Start() = %v, want a deadline error", err)
	}
	left, err := os.ReadDir(os.Getenv("TMPDIR"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Errorf("Start left %v behind", left)
	}
}

func TestSandboxRejectsBadOptions(t *testing.T) {
	opts := docker.DefaultOptions()
	opts.PostgresVersion, opts.MemoryBytes = 9, 1
	_, err := docker.Start(t.Context(), newEngine(t), opts)
	if err == nil || !strings.Contains(err.Error(), "14 to 17") || !strings.Contains(err.Error(), "256 MB") {
		t.Fatalf("Start() = %v, want both problems", err)
	}
}
