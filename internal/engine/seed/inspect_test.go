package seed

import (
	"os"
	"strings"
	"testing"
)

func TestCountTables(t *testing.T) {
	shop, err := os.ReadFile("../../../test/scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		sql    string
		tables int
		want   string // a part of the error
	}{
		"shop":       {string(shop), 4, ""},
		"pg_dump 17": {"\\restrict abc\nSET x = 1;\nCREATE TABLE a (n int);\nCOMMENT ON TABLE a IS 'COPY a FROM stdin;';\n\\unrestrict abc\n", 1, ""},
		"partitions": {"CREATE TABLE a (n int) PARTITION BY RANGE (n); CREATE TABLE a1 PARTITION OF a FOR VALUES FROM (1) TO (2)", 1, ""},
		"copied":     {"CREATE TABLE a (n int);\nCOPY public.a (n) FROM stdin;\n1\n\\.\n", 0, "--schema-only"},
		"inserted":   {"CREATE TABLE a (n int);\nINSERT INTO a VALUES (1);", 0, "--schema-only"},
		"typo":       {"CREATE TABLE a (n int);\n-- é\nCREATE TABEL b (n int);", 0, "line 3: syntax error"},
		"no tables":  {"CREATE EXTENSION citext;", 0, "no tables"},
	}
	for name, c := range cases {
		tables, err := CountTables(c.sql)
		if tables != c.tables || (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %d, %v", name, tables, err)
		}
	}
}

// The parser gets much slower with long files, so we give it one statement at a
// time. To measure it, run go test -bench CountTables ./internal/engine/seed.
func BenchmarkCountTables(b *testing.B) {
	const one = "CREATE TABLE t (id bigint PRIMARY KEY, name text NOT NULL DEFAULT 'x', at timestamptz DEFAULT now());\n"
	dump := strings.Repeat(one, 5000)
	for b.Loop() {
		if _, err := CountTables(dump); err != nil {
			b.Fatal(err)
		}
	}
}
