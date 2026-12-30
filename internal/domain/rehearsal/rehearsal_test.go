package rehearsal_test

import (
	"strings"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

func valid() rehearsal.Spec {
	return rehearsal.Spec{
		Name: "Add an index", SchemaSQL: "CREATE TABLE a ()", MigrationSQL: "DROP TABLE a", Settings: rehearsal.DefaultSettings(),
	}
}

func TestValidate(t *testing.T) {
	tests := map[string]struct {
		change func(*rehearsal.Spec)
		want   string
	}{
		"valid":            {func(*rehearsal.Spec) {}, ""},
		"longest name":     {func(s *rehearsal.Spec) { s.Name = strings.Repeat("é", 100) }, ""},
		"no name":          {func(s *rehearsal.Spec) { s.Name = "  " }, "Give the rehearsal a name."},
		"long name":        {func(s *rehearsal.Spec) { s.Name = strings.Repeat("a", 101) }, "at most 100 characters"},
		"no schema":        {func(s *rehearsal.Spec) { s.SchemaSQL = "\n" }, "The schema is empty."},
		"no migration":     {func(s *rehearsal.Spec) { s.MigrationSQL = "" }, "The migration is empty."},
		"large migration":  {func(s *rehearsal.Spec) { s.MigrationSQL = strings.Repeat("a", 1<<20+1) }, "at most 1 MB"},
		"zero byte":        {func(s *rehearsal.Spec) { s.SchemaSQL = "a\x00" }, "zero byte"},
		"old PostgreSQL":   {func(s *rehearsal.Spec) { s.Settings.PostgresVersion = 13 }, "Choose PostgreSQL 14"},
		"no rows":          {func(s *rehearsal.Spec) { s.Settings.Rows = 0 }, "between 1 and 5000000 rows"},
		"too much traffic": {func(s *rehearsal.Spec) { s.Settings.TrafficRate = 1001 }, "between 1 and 1000 requests"},
		"tiny limit":       {func(s *rehearsal.Spec) { s.Settings.RiskyMs = 0 }, "between 10 and 600000 milliseconds"},
		"mixed up limits":  {func(s *rehearsal.Spec) { s.Settings.RiskyMs = 1001 }, "cannot be below"},
		"equal limits":     {func(s *rehearsal.Spec) { s.Settings.RiskyMs = 1000 }, ""},
		"slow query":       {func(s *rehearsal.Spec) { s.Settings.SlowQuerySeconds = 26 }, "at most 25 seconds"},
		"sizes":            {func(s *rehearsal.Spec) { s.Settings.TableSizes = rehearsal.TableSizes{"billing.a": 9e12} }, ""},
		"negative size":    {func(s *rehearsal.Spec) { s.Settings.TableSizes = rehearsal.TableSizes{"a": -1} }, "fewer than 0 rows"},
		"size of nothing":  {func(s *rehearsal.Spec) { s.Settings.TableSizes = rehearsal.TableSizes{"": 1} }, "a name that PostgreSQL does not allow"},
		"two problems":     {func(s *rehearsal.Spec) { s.Name, s.SchemaSQL = "", "" }, "Give the rehearsal a name.\nThe schema is empty."},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			spec := valid()
			tc.change(&spec)
			got := ""
			if err := spec.Validate(); err != nil {
				got = err.Error()
			}
			if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
				t.Fatalf("Validate() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSame(t *testing.T) {
	a, b := valid(), valid()
	b.Settings.TableSizes = rehearsal.TableSizes{}
	if !a.Same(b) {
		t.Error("no sizes and empty sizes should be the same")
	}
	b.Settings.TableSizes = rehearsal.TableSizes{"a": 1}
	if a.Same(b) {
		t.Error("different sizes should not be the same")
	}
}
