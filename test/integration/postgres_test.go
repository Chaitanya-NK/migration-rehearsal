// Package integration tests the adapters against a real PostgreSQL server.
package integration

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

// newDatabase creates a migrated database that only this test uses.
func newDatabase(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("TEST_DATABASE_URL must be set in CI")
		}
		t.Skip("set TEST_DATABASE_URL to run the integration tests")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_" + strings.ToLower(rand.Text())
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, "DROP DATABASE "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("drop test database: %v", err)
		}
		_ = conn.Close(ctx)
	})
	u, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err := postgres.Migrate(ctx, u.String(), slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.Open(ctx, u.String(), "integration-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool, u.String()
}

func TestMigrateTwiceIsHarmless(t *testing.T) {
	_, dsn := newDatabase(t)
	if err := postgres.Migrate(t.Context(), dsn, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
}

func TestHeartbeats(t *testing.T) {
	pool, _ := newDatabase(t)
	store := postgres.NewHeartbeats(pool)
	ctx := t.Context()

	if hb, err := store.Latest(ctx); err != nil || hb != nil {
		t.Fatalf("Latest() on an empty table = %v, %v; want nil, nil", hb, err)
	}

	start := time.Now().UTC().Truncate(time.Microsecond)
	for _, hb := range []system.Heartbeat{
		{WorkerID: "old", Version: "v1", LastSeenAt: start.Add(-48 * time.Hour)},
		{WorkerID: "a", Version: "v1", LastSeenAt: start.Add(-time.Minute)},
		{WorkerID: "a", Version: "v2", LastSeenAt: start},
	} {
		if err := store.Record(ctx, hb); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.WorkerID != "a" || got.Version != "v2" || !got.LastSeenAt.Equal(start) {
		t.Fatalf("Latest() = %+v", got)
	}
	if n, err := store.DeleteBefore(ctx, start.Add(-24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("DeleteBefore() = %d, %v; want 1 row", n, err)
	}
}
