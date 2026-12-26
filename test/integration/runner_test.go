package integration

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
)

func shop(t *testing.T, rows int64) *docker.Sandbox {
	t.Helper()
	schema, err := os.ReadFile("../scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	sandbox := startSandbox(t, docker.DefaultOptions())
	if err := seed.LoadSchema(t.Context(), sandbox.MigratorURL, string(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Run(t.Context(), sandbox.AdminURL, seed.Options{Rows: rows}); err != nil {
		t.Fatal(err)
	}
	return sandbox
}

func migrate(t *testing.T, sandbox *docker.Sandbox, sql string, oneTransaction bool) runner.Result {
	t.Helper()
	statements, err := runner.Split(sql)
	if err != nil {
		t.Fatal(err)
	}
	result, err := runner.Run(t.Context(), runner.Options{
		MigratorURL: sandbox.MigratorURL, AdminURL: sandbox.AdminURL, Statements: statements, OneTransaction: oneTransaction,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// describe turns locks into text such as "orders SHARE, customers EXCLUSIVE".
func describe(step runner.Step) string {
	var out []string
	for _, l := range step.Locks {
		out = append(out, l.Table+" "+l.Mode.String())
	}
	return strings.Join(out, ", ")
}

// later runs a statement after a delay, while the test goes on.
func later(t *testing.T, delay time.Duration, conn *pgx.Conn, sql string) <-chan error {
	t.Helper()
	finished := make(chan error, 1)
	go func() {
		time.Sleep(delay)
		_, err := conn.Exec(t.Context(), sql)
		finished <- err
	}()
	return finished
}

// The expected locks are those in the PostgreSQL manual.
func TestRunnerFindsEveryLock(t *testing.T) {
	sandbox := shop(t, 200_000) // enough for the watcher to catch the second statement
	result := migrate(t, sandbox, `
CREATE INDEX a ON orders (status);
CREATE INDEX CONCURRENTLY b ON orders (total);
ALTER TABLE products RENAME COLUMN name TO title;
CREATE TABLE notes (id int PRIMARY KEY, customer_id bigint);
ALTER TABLE notes ADD FOREIGN KEY (customer_id) REFERENCES customers;
UPDATE products SET stock = 1;
SET lock_timeout = '1s';
DO $$ BEGIN PERFORM count(*) FROM orders; COMMIT; END $$;
`, false)
	if result.Problem != "" {
		t.Fatal(result.Problem)
	}
	want := []string{
		"orders SHARE",
		"orders SHARE UPDATE EXCLUSIVE",
		"products ACCESS EXCLUSIVE",
		"",
		"customers SHARE ROW EXCLUSIVE",
		"products ROW EXCLUSIVE",
		"",
	}
	for i, w := range want {
		if got := describe(result.Steps[i]); got != w {
			t.Errorf("%s\ngot locks %q, want %q", result.Steps[i].SQL, got, w)
		}
	}
	if len(result.Steps) != 8 {
		t.Errorf("ran %d steps, want 8", len(result.Steps))
	}
}

func TestRunnerKeepsLocksUntilCommit(t *testing.T) {
	const sql = "ALTER TABLE orders ADD COLUMN note text; SELECT pg_sleep(1)"
	separate := migrate(t, shop(t, 100), sql, false)
	if held := separate.Steps[0].Locks[0].For; held > 700*time.Millisecond {
		t.Errorf("on its own, the lock lasted %s", held)
	}
	together := migrate(t, shop(t, 100), sql, true)
	if len(together.Steps) != 4 { // BEGIN and COMMIT count too
		t.Fatalf("ran %d steps, want 4", len(together.Steps))
	}
	if held := together.Steps[1].Locks[0].For; held < time.Second {
		t.Errorf("in one transaction, the lock lasted only %s", held)
	}
	if got := describe(together.Steps[2]) + describe(together.Steps[3]); got != "" {
		t.Errorf("later steps must not repeat the lock, but have %q", got)
	}
}

// One slow report makes the migration wait, and the migration makes everyone
// else wait. This is how a change that needs a millisecond stops a whole site.
func TestRunnerSeesTheQueue(t *testing.T) {
	sandbox := shop(t, 100)
	report, reader := connect(t, sandbox.MigratorURL), connect(t, sandbox.MigratorURL)
	exec(t, report, "BEGIN; SELECT count(*) FROM orders")
	read := later(t, 500*time.Millisecond, reader, "SELECT count(*) FROM orders") // the migration queues by then
	committed := later(t, 1500*time.Millisecond, report, "COMMIT")
	step := migrate(t, sandbox, "ALTER TABLE orders ADD COLUMN note text", false).Steps[0]
	if err := errors.Join(<-read, <-committed); err != nil {
		t.Fatal(err)
	}

	if step.Queued < time.Second || step.Queued > step.Took {
		t.Errorf("queued for %s of %s, want more than a second", step.Queued, step.Took)
	}
	if len(step.Waits) != 1 {
		t.Fatalf("waits = %+v, want the reader", step.Waits)
	}
	w := step.Waits[0]
	if w.Table != "orders" || w.Mode.String() != "ACCESS SHARE" || w.Requests != 1 || w.Longest < 700*time.Millisecond {
		t.Errorf("wait = %+v, want one reader of orders, for about a second", w)
	}
}

func TestRunnerSeesRowWaits(t *testing.T) {
	sandbox := shop(t, 100)
	customer := connect(t, sandbox.MigratorURL)
	bought := later(t, 300*time.Millisecond, customer, "UPDATE products SET stock = 2 WHERE id = 1")
	result := migrate(t, sandbox, "UPDATE products SET stock = 1; SELECT pg_sleep(1)", true)
	if err := <-bought; err != nil {
		t.Fatal(err)
	}
	waits := result.Steps[2].Waits
	if len(waits) != 1 || waits[0].Table != "products" || waits[0].Mode != 0 {
		t.Errorf("waits = %+v, want one for a row of products", waits)
	}
}

func TestRunnerStopsAtTheFirstProblem(t *testing.T) {
	sandbox := shop(t, 100)
	conn := connect(t, sandbox.MigratorURL)
	cases := map[string]struct {
		sql     string
		one     bool
		problem string
		tables  string // which of the new tables remain
	}{
		"separate":     {"CREATE TABLE new_a ();\nSELECT oops;\nCREATE TABLE new_b ()", false, `line 2: column "oops" does not exist (42703)`, "new_a"},
		"together":     {"CREATE TABLE new_c (); SELECT oops", true, `line 1: column "oops"`, ""},
		"never commit": {"BEGIN; CREATE TABLE new_d ()", false, "never commits", ""},
		"concurrently": {"CREATE INDEX CONCURRENTLY ON orders (total)", true, "cannot run inside a transaction block", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			exec(t, conn, "DROP TABLE IF EXISTS new_a")
			if got := migrate(t, sandbox, c.sql, c.one).Problem; !strings.Contains(got, c.problem) {
				t.Errorf("problem = %q, want %q", got, c.problem)
			}
			rows, _ := conn.Query(t.Context(), `SELECT relname::text FROM pg_class WHERE relname LIKE 'new\_%' AND relkind = 'r'`)
			got, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			if slices.Sort(got); strings.Join(got, ",") != c.tables {
				t.Errorf("tables %v remain, want %q", got, c.tables)
			}
		})
	}
}
