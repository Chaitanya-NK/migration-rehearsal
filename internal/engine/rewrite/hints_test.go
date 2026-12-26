package rewrite

import (
	"strings"
	"testing"
)

func TestHints(t *testing.T) {
	cases := map[string]struct {
		one bool
		sql string
		// For each hint "line:" or "line!" for a mistake, and a part of the text.
		want []string
	}{
		"nothing yet": {false, " \n", nil},
		"good": {false, "SET lock_timeout = '2s'; CREATE INDEX CONCURRENTLY a ON orders (b); ALTER TABLE orders ADD COLUMN n int NOT NULL DEFAULT 0; " +
			"ALTER TABLE orders ADD CHECK (n > 0) NOT VALID; UPDATE orders SET n = 1 WHERE id = 2; ANALYZE", nil},
		"new table": {true, "CREATE TABLE a (id int); CREATE INDEX ON a (id); ALTER TABLE a ALTER id SET NOT NULL; UPDATE a SET id = 1", nil},
		"locks": {
			false, "CREATE INDEX i ON orders (a);\nALTER TABLE orders\n  ALTER a SET NOT NULL, ADD FOREIGN KEY (a) REFERENCES billing.b;\nDELETE FROM orders",
			[]string{"1:stops writes to orders", "2:empty values in a", "2:writes to orders and billing.b", "4:DELETE without WHERE"},
		},
		"columns": {
			false, "ALTER TABLE a ADD b uuid DEFAULT gen_random_uuid(), ADD c int NOT NULL, ADD d serial, DROP e",
			[]string{"1:its own value for b", "1:fails if a has any rows", "1:its own value for d", "1:still use the column e"},
		},
		"typo":               {false, "SELECT 1;\n\nALTER TABEL orders\n  ADD COLUMN a int;", []string{`3!Syntax error at or near "TABEL".`}},
		"typo further below": {false, "ALTER TABLE orders\n  ADD COLUMN é int,\n  ADD COLUM b int c;", []string{`3!Syntax error at or near "int".`}},
		"unfinished":         {false, "SELECT 1;\nSELECT 'a", []string{"2!This string never ends."}},
		"alone":              {true, "CREATE INDEX CONCURRENTLY a ON orders (b)", []string{"1!cannot run in a transaction"}},
		"own transaction":    {false, "BEGIN;\nDROP INDEX CONCURRENTLY a;\nCOMMIT;\nDROP INDEX CONCURRENTLY b", []string{"2!cannot run in a transaction"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			hints := Hints(c.sql, c.one)
			if len(hints) != len(c.want) {
				t.Fatalf("got %+v, want %q", hints, c.want)
			}
			for i, h := range hints {
				line, text, _ := strings.Cut(c.want[i], c.want[i][1:2])
				if string(rune('0'+h.Line)) != line || h.Mistake != (c.want[i][1] == '!') || !strings.Contains(h.Text, text) {
					t.Errorf("got %+v, want %q", h, c.want[i])
				}
			}
		})
	}
}
