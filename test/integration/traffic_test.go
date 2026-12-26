package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

// startTraffic sends traffic to a small shop. The connection it returns belongs
// to the migrator, who can get in the way.
func startTraffic(t *testing.T, opts traffic.Options) (*traffic.Run, *pgx.Conn) {
	t.Helper()
	schema, err := os.ReadFile("../scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	sandbox := startSandbox(t, docker.DefaultOptions())
	if err := seed.LoadSchema(t.Context(), sandbox.MigratorURL, string(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Run(t.Context(), sandbox.AdminURL, seed.Options{Rows: 2000}); err != nil {
		t.Fatal(err)
	}
	conn := connect(t, sandbox.MigratorURL)
	run, err := traffic.Start(t.Context(), sandbox.MigratorURL, opts)
	if err != nil {
		t.Fatal(err)
	}
	return run, conn
}

func exec(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.Exec(context.WithoutCancel(t.Context()), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func byOperation(samples []traffic.Sample) map[traffic.Operation]traffic.Stats {
	out := map[traffic.Operation]traffic.Stats{}
	for _, s := range traffic.Summarize(samples) {
		out[s.Operation] = s
	}
	return out
}

var (
	readOrders  = traffic.Operation{Kind: traffic.Read, Table: "orders"}
	writeOrders = traffic.Operation{Kind: traffic.Write, Table: "orders"}
)

func TestTrafficFindsBlockedWrites(t *testing.T) {
	run, conn := startTraffic(t, traffic.DefaultOptions())
	time.Sleep(time.Second)
	// CREATE INDEX takes this same lock: others may read, but not write.
	exec(t, conn, "BEGIN; LOCK TABLE orders IN SHARE MODE")
	time.Sleep(2 * time.Second)
	status := run.Status()
	exec(t, conn, "COMMIT")
	stats := byOperation(run.Stop(10 * time.Second))

	if len(status.Stuck) != 1 || status.Stuck[0].Operation != writeOrders {
		t.Errorf("stuck = %+v, want only writes to orders", status.Stuck)
	}
	if len(stats) != 8 {
		t.Errorf("got %d operations, want a read and a write for each of 4 tables", len(stats))
	}
	for op, s := range stats {
		if s.Failed+s.Unfinished > 0 {
			t.Errorf("%v: %d failed and %d unfinished: %s", op, s.Failed, s.Unfinished, s.FirstError)
		}
		if blocked := s.Max > 1500*time.Millisecond; blocked != (op == writeOrders) {
			t.Errorf("%v took up to %s", op, s.Max)
		}
	}
	// The stuck requests must not have held back those that came after them.
	if r, w := stats[readOrders].Requests, stats[writeOrders].Requests; w < r-1 || w > r+1 {
		t.Errorf("sent %d reads but %d writes", r, w)
	}
}

func TestTrafficFindsBrokenQueries(t *testing.T) {
	run, conn := startTraffic(t, traffic.DefaultOptions())
	exec(t, conn, "ALTER TABLE orders RENAME COLUMN status TO state; ALTER TABLE customers ADD COLUMN phone text")
	time.Sleep(time.Second)
	for op, s := range byOperation(run.Stop(10 * time.Second)) {
		if op == readOrders || op == writeOrders {
			if !strings.Contains(s.FirstError, `"status" does not exist`) {
				t.Errorf("%v: first error = %q, want the missing column", op, s.FirstError)
			}
		} else if s.Failed > 0 {
			t.Errorf("%v failed: %s", op, s.FirstError)
		}
	}
}

func TestTrafficGivesUp(t *testing.T) {
	opts := traffic.DefaultOptions()
	opts.Timeout = 500 * time.Millisecond
	run, conn := startTraffic(t, opts)
	exec(t, conn, "BEGIN; LOCK TABLE orders IN ACCESS EXCLUSIVE MODE")
	time.Sleep(1500 * time.Millisecond)
	start := time.Now()
	stats := byOperation(run.Stop(0)) // while the table is still locked
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("Stop took %s", took)
	}
	for _, op := range []traffic.Operation{readOrders, writeOrders} {
		s := stats[op]
		if s.FirstError != "no answer within 500ms" || s.Unfinished == 0 {
			t.Errorf("%v: first error = %q, unfinished = %d", op, s.FirstError, s.Unfinished)
		}
	}
	// Nobody may be left in the queue for the lock.
	if n := queryText(t, conn, "SELECT count(*)::text FROM pg_locks WHERE NOT granted"); n != "0" {
		t.Errorf("%s requests still wait for a lock", n)
	}
}
