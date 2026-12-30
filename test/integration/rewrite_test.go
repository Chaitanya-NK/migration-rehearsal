package integration

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/rewrite"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// stateQuery describes everything that a migration can leave behind.
const stateQuery = `
SELECT format('column %s.%s %s, not null %s, default %s', attrelid::regclass, attname, format_type(atttypid, atttypmod), attnotnull,
              pg_get_expr(adbin, adrelid))
FROM pg_attribute JOIN pg_class c ON c.oid = attrelid LEFT JOIN pg_attrdef ON adrelid = attrelid AND adnum = attnum
WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND attnum > 0 AND NOT attisdropped
UNION ALL
SELECT format('constraint %s on %s: %s, valid %s', conname, conrelid::regclass, pg_get_constraintdef(oid), convalidated)
FROM pg_constraint WHERE connamespace = 'public'::regnamespace
UNION ALL
SELECT format('index %s, valid %s', pg_get_indexdef(indexrelid), indisvalid)
FROM pg_index WHERE indrelid::regclass::text NOT LIKE 'pg\_%'
UNION ALL
SELECT format('comment on %s, column %s: %s', objoid::regclass, (SELECT attname FROM pg_attribute WHERE attrelid = objoid AND attnum = objsubid), description)
FROM pg_description WHERE classoid = 'pg_class'::regclass AND objoid >= 16384
UNION ALL
SELECT format('trigger %s, function %s', (SELECT count(*) FROM pg_trigger WHERE NOT tgisinternal), (SELECT count(*) FROM pg_proc WHERE oid >= 16384))
ORDER BY 1`

func state(t *testing.T, conn *pgx.Conn, rowsQuery string) string {
	t.Helper()
	rows, _ := conn.Query(t.Context(), stateQuery)
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var data string
	if err := conn.QueryRow(t.Context(), "SELECT ("+rowsQuery+")::text").Scan(&data); err != nil {
		t.Fatal(err)
	}
	return strings.Join(append(lines, "rows: "+data), "\n")
}

// The safer version must end with the same database, and must be safe.
func TestSaferVersionDoesTheSame(t *testing.T) {
	file := func(name string) string {
		sql, err := os.ReadFile("../scenarios/shop/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(sql)
	}
	cases := map[string]struct {
		sql  string
		rows string // a query for one value, which must be the same in both
	}{
		"index":         {file("index.sql"), "SELECT 1"},
		"filled column": {file("add_column.sql"), "SELECT count(*) FROM orders WHERE paid = (status = 'paid')"},
		"foreign key": {
			"CREATE TABLE notes (id int PRIMARY KEY);\nALTER TABLE orders ADD COLUMN note_id int;\nALTER TABLE orders ADD FOREIGN KEY (note_id) REFERENCES notes ON DELETE SET NULL",
			"SELECT count(*) FROM orders",
		},
		// Two checks on this column exist, or will, so the name needs a number.
		"check":  {"ALTER TABLE products ADD CHECK (stock >= 0)", "SELECT 1"},
		"unique": {"ALTER TABLE orders ADD UNIQUE (id, status) DEFERRABLE", "SELECT 1"},
		"primary key": {
			"ALTER TABLE order_items DROP CONSTRAINT order_items_pkey;\nALTER TABLE order_items ADD COLUMN line int DEFAULT 1;\n" +
				"ALTER TABLE order_items ADD PRIMARY KEY (order_id, product_id, line)",
			"SELECT count(*) FROM order_items",
		},
		"different value for each row": {
			"ALTER TABLE orders ADD COLUMN ref uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE, ADD COLUMN n int NOT NULL DEFAULT 7 CHECK (n > 0)",
			"SELECT count(DISTINCT ref) || ' ' || sum(n) FROM orders",
		},
		"update with a composite key": {
			"UPDATE order_items i SET quantity = 20 - quantity % 7 FROM products p\nWHERE p.id = i.product_id AND (p.stock > 100 OR p.stock < 50) -- the popular ones",
			"SELECT count(*) || ' ' || sum(quantity * product_id) FROM order_items",
		},
		"delete": {"DELETE FROM order_items WHERE quantity < 15", "SELECT count(*) || ' ' || min(quantity) FROM order_items"},
		"drop indexes": {
			"CREATE INDEX one ON orders (total); DROP INDEX one, orders_customer_id_idx; UPDATE orders SET total = total + 1", "SELECT count(*) FROM orders",
		},
		"own transaction": {
			"BEGIN;\nSET LOCAL lock_timeout = '3s';\nCREATE INDEX a ON orders (total);\nALTER TABLE customers ALTER COLUMN referred_by SET DEFAULT 1;\nCOMMIT;", "SELECT 1",
		},
		"type of a column with a check": {"ALTER TABLE products ALTER COLUMN stock TYPE bigint", "SELECT sum(stock) FROM products"},
		"type with a formula":           {"ALTER TABLE products ALTER COLUMN price TYPE integer USING round(price * 100)", "SELECT sum(price) FROM products"},
		"type of a column with indexes": {
			"ALTER TABLE customers ALTER COLUMN full_name TYPE varchar(300), ALTER COLUMN created_at TYPE timestamp USING created_at AT TIME ZONE 'UTC'",
			"SELECT count(DISTINCT full_name) || ' ' || max(created_at) FROM customers",
		},
		"added twice": { // nothing is NULL, so an increase shows a row that was changed twice
			"UPDATE products SET stock = stock / 2 + 1", "SELECT sum(stock) FROM products",
		},
	}
	// These columns need something to lose first.
	const setup = `
CREATE INDEX customers_name_idx ON customers (lower(full_name), created_at DESC) WHERE full_name <> '';
CREATE UNIQUE INDEX customers_created_idx ON customers (created_at, id) INCLUDE (full_name);
COMMENT ON COLUMN customers.full_name IS 'It''s the name';`
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			before := shop(t, 5000)
			exec(t, connect(t, before.AdminURL), setup)
			facts, err := rewrite.ReadFacts(t.Context(), before.AdminURL)
			if err != nil {
				t.Fatal(err)
			}
			original := migrate(t, before, c.sql, false)
			if original.Problem != "" {
				t.Fatal(original.Problem)
			}
			plan, err := rewrite.Safer(c.sql, original.Steps, facts, 0)
			if err != nil || plan.SQL == "" || len(plan.Advice) > 0 {
				t.Fatalf("got no complete plan: %+v, %v", plan, err)
			}

			after := shop(t, 5000)
			exec(t, connect(t, after.AdminURL), setup)
			load, err := traffic.Start(t.Context(), after.MigratorURL, traffic.DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			result := migrate(t, after, plan.SQL, false)
			report := verdict.Judge(result, load.Started(), load.Stop(10*time.Second), verdict.DefaultLimits())
			if result.Problem != "" || report.Level > verdict.Note {
				t.Errorf("the safer version is %s: %+v\n%s", report.Level, report.Findings, plan.SQL)
			}
			want, got := state(t, connect(t, before.AdminURL), c.rows), state(t, connect(t, after.AdminURL), c.rows)
			if got != want {
				t.Errorf("the safer version leaves\n%s\n\nbut the original leaves\n%s\n\n%s", got, want, plan.SQL)
			}
		})
	}
}
