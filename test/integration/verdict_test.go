package integration

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// These run one by one. A busy disk can stretch even a short lock.
func TestVerdicts(t *testing.T) {
	file := func(name string) string {
		sql, err := os.ReadFile("../scenarios/shop/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return string(sql)
	}
	cases := map[string]struct {
		sql  string
		one  bool
		want verdict.Level
		text string // of the worst finding
	}{
		"index":              {file("index.sql"), false, verdict.Dangerous, "stops writes to orders while it goes through"},
		"index concurrently": {file("index_concurrently.sql"), false, verdict.Safe, ""},
		"new column":         {"SET lock_timeout = '2s'; ALTER TABLE orders ADD COLUMN note text", false, verdict.Safe, ""},
		"filled column":      {file("add_column.sql"), true, verdict.Dangerous, "Meanwhile, line 2 goes through the rows of orders"},
		"longer text":        {"ALTER TABLE products ALTER COLUMN sku TYPE varchar(50)", false, verdict.Safe, "No lock_timeout"},
		// The same kind of change, but this column has a CHECK, so Postgres reads every row again.
		"text with a check": {"ALTER TABLE orders ALTER COLUMN status TYPE varchar(50)", false, verdict.Dangerous, "goes through the rows of orders"},
		"rewrite":           {"ALTER TABLE products ALTER COLUMN stock TYPE bigint", false, verdict.Dangerous, "stops reads and writes on products while"},
		"checked key":       {"ALTER TABLE orders ADD CHECK (total < 1e9)", false, verdict.Dangerous, "goes through the rows of orders"},
		"unchecked key":     {"ALTER TABLE orders ADD CHECK (total < 1e9) NOT VALID", false, verdict.Safe, "No lock_timeout"},
		"rename":            {"ALTER TABLE products RENAME COLUMN name TO title", false, verdict.Dangerous, `(read products, write products): ERROR: column "name" does not exist`},
		"big update":        {"UPDATE customers SET settings = '{}'", false, verdict.Risky, "changes 5000 rows of customers"},
		"mistake":           {"ALTER TABLE orderz ADD COLUMN note text", false, verdict.Dangerous, "The migration fails"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			sandbox := shop(t, 5000)
			load, err := traffic.Start(t.Context(), sandbox.MigratorURL, traffic.DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			time.Sleep(500 * time.Millisecond)
			result := migrate(t, sandbox, c.sql, c.one)
			time.Sleep(500 * time.Millisecond)
			report := verdict.Judge(result, load.Started(), load.Stop(10*time.Second), verdict.DefaultLimits())

			text := ""
			if len(report.Findings) > 0 {
				text = report.Findings[0].Text
				if step := report.Findings[0].Step; step < 0 {
					t.Errorf("no statement is blamed for %q", text)
				}
			}
			if report.Level != c.want || !strings.Contains(text, c.text) || (c.text == "" && text != "") {
				t.Errorf("got %s because of %q, want %s because of %q", report.Level, text, c.want, c.text)
			}
			// The timeline shows when requests failed. Only the rename makes any fail.
			for _, impact := range report.Impact {
				failed := slices.ContainsFunc(impact.Troubles, func(t verdict.Trouble) bool { return t.Failed })
				if want := name == "rename" && impact.Table == "products"; failed != want {
					t.Errorf("%v failed: %t, want %t", impact.Operation, failed, want)
				}
			}
			if len(report.Impact) != 8 {
				t.Errorf("the report covers %d operations, want 8", len(report.Impact))
			}
		})
	}
}
