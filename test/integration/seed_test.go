package integration

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
)

// awkward holds rules that are easy to get wrong.
const awkward = `
\restrict something-that-pg_dump-adds
CREATE SCHEMA billing;
CREATE TYPE mood AS ENUM ('sad', 'ok', 'happy');
CREATE DOMAIN rating AS integer CHECK (VALUE BETWEEN 1 AND 5);
CREATE TABLE tenants (id uuid PRIMARY KEY, name text NOT NULL UNIQUE);
CREATE TABLE users (
    tenant_id uuid NOT NULL REFERENCES tenants,
    id        bigint GENERATED ALWAYS AS IDENTITY,
    code      char(6) UNIQUE,
    moods     mood[] NOT NULL,
    score     rating,
    "Odd %"   text,
    PRIMARY KEY (tenant_id, id)
);
-- The tenant must be the same one that the user belongs to.
CREATE TABLE billing.invoices (
    id        bigserial PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants,
    user_id   bigint NOT NULL,
    status    varchar(20) NOT NULL CHECK (status IN ('new', 'it''s, [odd]')),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);
-- Only six different rows are possible.
CREATE TABLE shifts (mood mood, night boolean, UNIQUE (mood, night));
-- Neither of these can be filled first.
CREATE TABLE chickens (id int PRIMARY KEY, egg_id int NOT NULL);
CREATE TABLE eggs (id int PRIMARY KEY, chicken_id int NOT NULL REFERENCES chickens);
ALTER TABLE chickens ADD FOREIGN KEY (egg_id) REFERENCES eggs;
-- The user's own triggers must stay quiet.
CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'the trigger ran'; END $$;
CREATE TRIGGER refuse BEFORE INSERT ON tenants FOR EACH ROW EXECUTE FUNCTION refuse();
`

func seedSandbox(t *testing.T, schema string, opts seed.Options) (*pgx.Conn, []seed.Result) {
	t.Helper()
	sandbox := startSandbox(t, docker.DefaultOptions())
	if err := seed.LoadSchema(t.Context(), sandbox.MigratorURL, schema); err != nil {
		t.Fatal(err)
	}
	results, err := seed.Run(t.Context(), sandbox.AdminURL, opts)
	if err != nil {
		t.Fatal(err)
	}
	return connect(t, sandbox.AdminURL), results
}

func queryText(t *testing.T, conn *pgx.Conn, sql string) string {
	t.Helper()
	var text string
	if err := conn.QueryRow(t.Context(), sql).Scan(&text); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return text
}

// recheckForeignKeys makes Postgres look up every reference again, because the
// generator skips that while it inserts.
func recheckForeignKeys(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	const recheck = `
DO $$
DECLARE k record;
BEGIN
    UPDATE pg_constraint SET convalidated = false WHERE contype = 'f';
    FOR k IN SELECT conrelid::regclass AS tab, conname FROM pg_constraint WHERE contype = 'f' LOOP
        EXECUTE format('ALTER TABLE %s VALIDATE CONSTRAINT %I', k.tab, k.conname);
    END LOOP;
END $$`
	if _, err := conn.Exec(t.Context(), recheck); err != nil {
		t.Error(err)
	}
}

func TestSeedAwkwardSchema(t *testing.T) {
	conn, results := seedSandbox(t, awkward, seed.Options{Rows: 2000, Tables: map[string]int64{"billing.invoices": 5000}})
	recheckForeignKeys(t, conn)

	want := map[string]int64{
		"billing.invoices": 5000, "chickens": 2000, "eggs": 2000, "shifts": 6, "tenants": 2000, "users": 2000,
	}
	if len(results) != len(want) {
		t.Errorf("filled %v, want %d tables", results, len(want))
	}
	for _, r := range results {
		var rows int64
		if err := conn.QueryRow(t.Context(), "SELECT count(*) FROM "+r.Table).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if r.Rows != want[r.Table] || rows != r.Rows {
			t.Errorf("%s: reported %d rows and has %d, want %d", r.Table, r.Rows, rows, want[r.Table])
		}
	}
	next := queryText(t, conn, "SELECT nextval('billing.invoices_id_seq')::text")
	if next != "5001" {
		t.Errorf("the next invoice is %s, want 5001", next)
	}
}

func TestSeedIsRepeatable(t *testing.T) {
	schema, err := os.ReadFile("../scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	const fingerprint = `SELECT md5(string_agg(o::text || i::text || c::text || p::text, '' ORDER BY i.order_id, i.product_id))
FROM order_items i JOIN orders o ON o.id = i.order_id JOIN customers c ON c.id = o.customer_id JOIN products p ON p.id = i.product_id`
	var prints []string
	for range 2 {
		conn, _ := seedSandbox(t, string(schema), seed.Options{Rows: 1000})
		recheckForeignKeys(t, conn)
		prints = append(prints, queryText(t, conn, fingerprint))
	}
	if prints[0] != prints[1] {
		t.Error("two runs created different data")
	}
}

func TestSeedExplainsWhatItCannotDo(t *testing.T) {
	sandbox := startSandbox(t, docker.DefaultOptions())
	conn := connect(t, sandbox.MigratorURL)
	cases := map[string]struct {
		schema string
		opts   seed.Options
		want   string
	}{
		"unknown type":  {"CREATE TABLE a (spot point NOT NULL)", seed.Options{Rows: 10}, "column spot has type point"},
		"unknown rule":  {"CREATE TABLE a (n int, CONSTRAINT lucky CHECK (n % 7 = 0))", seed.Options{Rows: 10}, "break the rule lucky"},
		"circular key":  {"CREATE TABLE a (id int PRIMARY KEY REFERENCES a)", seed.Options{Rows: 10}, "leads back to itself"},
		"missing table": {"CREATE TABLE a (n int)", seed.Options{Tables: map[string]int64{"b": 1}}, `no table called "b"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := conn.Exec(t.Context(), "DROP TABLE IF EXISTS a"); err != nil {
				t.Fatal(err)
			}
			if err := seed.LoadSchema(t.Context(), sandbox.MigratorURL, c.schema); err != nil {
				t.Fatal(err)
			}
			_, err := seed.Run(t.Context(), sandbox.AdminURL, c.opts)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("Run() = %v, want %q", err, c.want)
			}
		})
	}
}
