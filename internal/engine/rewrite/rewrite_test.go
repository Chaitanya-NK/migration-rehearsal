package rewrite

import (
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
)

func shopFacts() Facts {
	return Facts{
		Tables: map[string]Table{
			"orders":         {Key: []string{"id"}, NotNull: set([]string{"id", "status"})},
			"billing.Rows":   {Key: []string{"No"}},
			"events":         {Key: []string{"id"}, Partitioned: true},
			"log":            {},
			"order_products": {Key: []string{"order_id", "product_id"}},
		},
		Names: set([]string{"orders_total_check"}),
	}
}

func plan(t *testing.T, sql string) Plan {
	t.Helper()
	p, err := Safer(sql, nil, shopFacts(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if p.SQL != "" {
		if _, err := runner.Split(p.SQL); err != nil {
			t.Fatalf("the new file cannot be read: %v\n%s", err, p.SQL)
		}
	}
	return p
}

// The integration tests check what the new SQL does. These check how it looks.
func TestSaferSQL(t *testing.T) {
	cases := map[string]struct{ sql, want string }{
		"comments stay": {
			"-- For the search page.\nCREATE INDEX a\n    ON orders (status);\n-- the end", `-- For the search page.

-- Writes go on while this builds.
CREATE INDEX CONCURRENTLY a
    ON orders (status);

-- the end
`,
		},
		"own timeout": {
			"SET lock_timeout = '9s';\nALTER TABLE orders ADD CHECK (total > 0);\nDROP INDEX a;\nALTER TABLE orders ADD COLUMN x int", `SET lock_timeout = '9s';

-- This checks new rows only. The next statement checks the others, while everyone goes on.
ALTER TABLE orders ADD CONSTRAINT orders_total_check1 CHECK (total > 0) NOT VALID;
ALTER TABLE orders VALIDATE CONSTRAINT orders_total_check1;
SET lock_timeout = 0;
DROP INDEX CONCURRENTLY a;
SET lock_timeout = '9s';
ALTER TABLE orders ADD COLUMN x int;
`,
		},
		"goose": {
			"-- +goose Up\n-- +goose StatementBegin\nDELETE FROM billing.\"Rows\" WHERE old OR gone -- now\n;\n-- +goose StatementEnd\n\n-- +goose Down\nSELECT 1;\n", `-- +goose NO TRANSACTION
-- +goose Up

-- This changes a few rows at a time, so nobody waits for long.
-- +goose StatementBegin
DO $$
DECLARE
  batch_start record;
  batch_end record;
BEGIN
  SELECT "No" INTO batch_start FROM billing."Rows" ORDER BY "No" LIMIT 1;
  WHILE FOUND LOOP
    SELECT "No" INTO batch_end
    FROM (SELECT "No" FROM billing."Rows" WHERE "No" >= batch_start."No" ORDER BY "No" LIMIT 1000) AS batch
    ORDER BY "No" DESC LIMIT 1;

    DELETE FROM billing."Rows" WHERE (old OR gone -- now
)
      AND "Rows"."No" >= batch_start."No" AND "Rows"."No" <= batch_end."No";
    COMMIT;

    SELECT "No" INTO batch_start FROM billing."Rows" WHERE "No" > batch_end."No" ORDER BY "No" LIMIT 1;
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
`,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if name == "goose" {
				statements, err := runner.Split(c.sql)
				if err != nil {
					t.Fatal(err)
				}
				work := []runner.Work{{Table: "billing.Rows", Changed: 5000}}
				got, err := Safer(c.sql, []runner.Step{{Statement: statements[0], Work: work}}, shopFacts(), 0)
				if err != nil || got.SQL != c.want {
					t.Errorf("got\n%s\n%v", got.SQL, err)
				}
				return
			}
			if got := plan(t, c.sql).SQL; got != c.want {
				t.Errorf("got\n%s", got)
			}
		})
	}
}

func TestSaferLeavesGoodSQLAlone(t *testing.T) {
	for _, sql := range []string{
		"CREATE INDEX CONCURRENTLY a ON orders (status)",
		"CREATE TABLE notes (id int); CREATE INDEX a ON notes (id); ALTER TABLE notes ADD UNIQUE (id); UPDATE notes SET id = 1",
		"ALTER TABLE orders ALTER COLUMN status SET NOT NULL", // it is already
		"ALTER TABLE orders ADD COLUMN a timestamptz NOT NULL DEFAULT now()",
		"ALTER TABLE orders ADD CHECK (total > 0) NOT VALID",
		"UPDATE orders SET status = 'paid' WHERE id = 1",
	} {
		if p := plan(t, sql); p.SQL != "" || len(p.Changes)+len(p.Advice) > 0 {
			t.Errorf("%s\ngot %+v", sql, p)
		}
	}
}

// Some problems have no safe version that a program can write.
func TestSaferGivesAdvice(t *testing.T) {
	for sql, want := range map[string]string{
		"ALTER TABLE orders RENAME COLUMN total TO amount":                   "Add the column amount next to total",
		"ALTER TABLE orders RENAME TO purchases":                             "create a view with the old name orders",
		"ALTER TABLE orders DROP COLUMN total":                               "still uses the column total",
		"ALTER TABLE orders ADD COLUMN n bigserial":                          "bigserial gives every row its own value",
		"ALTER TABLE log ADD COLUMN ref uuid DEFAULT gen_random_uuid()":      "different for every row",
		"UPDATE log SET a = 1":                                               "in small groups",
		"UPDATE orders SET id = id + 1":                                      "in small groups",
		"UPDATE orders SET rank = (SELECT count(*) FROM orders)":             "in small groups",
		"CREATE INDEX a ON events (id)":                                      "on each partition",
		"ALTER TABLE events ADD FOREIGN KEY (order_id) REFERENCES orders":    "each partition",
		"VACUUM FULL orders":                                                 "pg_repack",
		"BEGIN; SAVEPOINT a; DROP INDEX x; ROLLBACK TO SAVEPOINT a; COMMIT;": "cannot be split",
	} {
		p := plan(t, sql)
		if p.SQL != "" || len(p.Advice) != 1 || !strings.Contains(p.Advice[0].Text, want) {
			t.Errorf("%s\ngot %+v, want advice with %q", sql, p, want)
		}
	}
}

func TestFreshNamesFit(t *testing.T) {
	r := rewriter{}
	long := strings.Repeat("é", 40) // 80 bytes
	first, second := r.freshName(long, "check"), r.freshName(long, "check")
	if len(first) > 63 || len(second) > 63 || first == second || !strings.HasSuffix(second, "1") {
		t.Errorf("got %q and %q", first, second)
	}
}

func TestSaferTypeChangeNeedsAFreeColumn(t *testing.T) {
	change := func(facts Table, sql string) Plan {
		t.Helper()
		statements, err := runner.Split(sql)
		if err != nil {
			t.Fatal(err)
		}
		var steps []runner.Step
		for _, s := range statements {
			steps = append(steps, runner.Step{Statement: s, Work: []runner.Work{{Table: "a", Read: 5000}}})
		}
		p, err := Safer(sql, steps, Facts{Tables: map[string]Table{"a": facts}}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	const sql = "ALTER TABLE a ALTER COLUMN n TYPE bigint"
	free := Table{Key: []string{"id"}, Columns: map[string]Column{"n": {}, "n_new": {}}}
	if p := change(free, sql); !strings.Contains(p.SQL, "ADD COLUMN n_new1 bigint") || len(p.Advice) > 0 {
		t.Errorf("got %+v", p)
	}
	for reason, facts := range map[string]Table{
		"it is part of a key":   {Key: free.Key, Columns: map[string]Column{"n": {Fixed: "it is part of a key"}}},
		"has no primary key":    {Columns: free.Columns},
		"triggers of the table": {Key: free.Key, Columns: free.Columns, Triggers: true},
	} {
		if p := change(facts, sql); p.SQL != "" || len(p.Advice) != 1 || !strings.Contains(p.Advice[0].Text, reason) {
			t.Errorf("got %+v, want advice because %s", p, reason)
		}
	}
	// The new index is not in the facts, so we would lose it.
	if p := change(free, "CREATE INDEX CONCURRENTLY i ON a (n); "+sql); p.SQL != "" || len(p.Advice) != 1 {
		t.Errorf("got %+v, want only advice", p)
	}
}

// A block tries again. The integration tests check that it stops nobody.
func TestRetry(t *testing.T) {
	const sql = "-- For the shop.\nCREATE TABLE notes (id int);\nCREATE FUNCTION f() RETURNS text LANGUAGE sql AS $retry$ SELECT 'x' $retry$;\nALTER TABLE orders ADD COLUMN x int;\nCREATE INDEX a ON orders (x);"
	got, err := Safer(sql, nil, shopFacts(), 100*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	const want = `-- For the shop.
CREATE TABLE notes (id int);
CREATE FUNCTION f() RETURNS text LANGUAGE sql AS $retry$ SELECT 'x' $retry$;
DO $retry$
BEGIN
  SET LOCAL lock_timeout = '100ms';
  FOR attempt IN 1..300 LOOP
    BEGIN
      ALTER TABLE orders ADD COLUMN x int;
      EXIT;
    EXCEPTION WHEN lock_not_available THEN
      IF attempt = 300 THEN RAISE; END IF;
      PERFORM pg_sleep(1); -- the others go on
    END;
  END LOOP;
END $retry$;

-- Writes go on while this builds.
CREATE INDEX CONCURRENTLY a ON orders (x);
`
	if got.SQL != want {
		t.Errorf("got\n%s\nwant\n%s", got.SQL, want)
	}
	if _, err := runner.Split(got.SQL); err != nil {
		t.Error(err)
	}
}
