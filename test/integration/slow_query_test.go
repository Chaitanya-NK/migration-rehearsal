package integration

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/pipeline"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

func rehearseShop(t *testing.T, in pipeline.Input) pipeline.Outcome {
	t.Helper()
	schema, err := os.ReadFile("../scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	sandbox := startSandbox(t, docker.DefaultOptions())
	in.AdminURL, in.MigratorURL, in.Schema = sandbox.AdminURL, sandbox.MigratorURL, string(schema)
	in.TrafficRate, in.Limits, in.On = 200, verdict.DefaultLimits(), func(pipeline.Event) {}
	out, err := pipeline.Run(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A statement that takes a moment can still stop everyone.
func TestSlowQuery(t *testing.T) {
	const slow = 4 * time.Second
	cases := map[string]struct {
		sql   string
		one   bool
		want  verdict.Level
		text  string // of any finding
		safer bool
	}{
		"quick change":       {"ALTER TABLE orders ADD COLUMN note text", true, verdict.Dangerous, "for a slow query on orders, and everyone who needs orders waited", true},
		"many steps":         {"ALTER TABLE products ALTER COLUMN stock TYPE bigint", false, verdict.Dangerous, "for a slow query on products", true},
		"gives up":           {"SET lock_timeout = '300ms'; ALTER TABLE orders ADD COLUMN note text", false, verdict.Risky, "This gives up", false},
		"index concurrently": {"CREATE INDEX CONCURRENTLY a ON orders (total)", false, verdict.Safe, "", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out := rehearseShop(t, pipeline.Input{Migration: c.sql, Rows: 5000, OneTransaction: c.one, SlowQuery: slow})
			var texts []string
			for _, f := range out.Report.Findings {
				texts = append(texts, f.Text)
			}
			if all := strings.Join(texts, "\n"); out.Report.Level != c.want || !strings.Contains(all, c.text) || (c.text == "" && all != "") {
				t.Errorf("got %s because of %q, want %s because of %q", out.Report.Level, all, c.want, c.text)
			}
			if (out.Safer.SQL != "") != c.safer {
				t.Fatalf("got the safer version %q", out.Safer.SQL)
			}
			if !c.safer {
				return
			}
			better := rehearseShop(t, pipeline.Input{Migration: out.Safer.SQL, Rows: 5000, SlowQuery: slow})
			if better.Migration.Problem != "" || better.Report.Level > verdict.Note {
				t.Errorf("the safer version is %s: %+v\n%s\n%+v", better.Report.Level, better.Report.Findings, out.Safer.SQL, better.Migration)
			}
			if better.Migration.Took < slow {
				t.Errorf("the safer version was done after %s, but the slow query took %s", better.Migration.Took, slow)
			}
		})
	}
}
