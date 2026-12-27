package pullrequest

import (
	"slices"
	"strings"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

func TestMigrations(t *testing.T) {
	got := Migrations([]string{
		"db/V10__b.sql", "db/V2__a.sql", "db/V2__a.down.sql", "db/README.md", "db2/x.sql", "db/0003_c/up.sql", "db/0003_c/down.sql", "db/V02__z.SQL",
	}, "db")
	want := []string{"db/0003_c/up.sql", "db/V2__a.sql", "db/V02__z.SQL", "db/V10__b.sql"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := Migrations([]string{"b.sql", "x/a.sql"}, ""); len(got) != 2 {
		t.Errorf("in the whole repository: %q", got)
	}
}

func TestCombineKeepsLines(t *testing.T) {
	m := Combine([]File{
		{"db/1.sql", "\ufeff-- +goose NO TRANSACTION\r\n-- +goose Up\r\nCREATE INDEX a;\r\n-- +goose Down\r\nDROP INDEX a;\r\n"},
		{"db/2.sql", "\nALTER TABLE b"},
		{"db/3.sql", "SELECT 3; -- done;"},
		{"db/4.sql", "SELECT 4;\n\n"},
	})
	if strings.Contains(m.SQL, "DROP") || !m.NoTransaction || m.Name != "1 and 3 more" {
		t.Errorf("Combine() = %+v", m)
	}
	if n := strings.Count(m.SQL, "\n;\n"); n != 2 {
		t.Errorf("%d extra semicolons, want 2:\n%s", n, m.SQL)
	}
	lines := strings.Split(m.SQL, "\n")
	for text, want := range map[string]string{"CREATE INDEX a;": "db/1.sql:3", "ALTER TABLE b": "db/2.sql:2", "SELECT 3; -- done;": "db/3.sql:1", "SELECT 4;": "db/4.sql:1"} {
		at := slices.Index(lines, text) + 1
		if file, line := Locate(m.Sections, at); file+":"+string(rune('0'+line)) != want {
			t.Errorf("%q is at %s:%d, want %s", text, file, line, want)
		}
	}
	one := Combine([]File{{"prisma/20261227_add/migration.sql", "SELECT 1"}})
	if one.SQL != "SELECT 1" || one.Name != "20261227_add" || one.NoTransaction {
		t.Errorf("one file = %+v", one)
	}
	for name, sql := range map[string]string{"dbmate": "-- migrate:up transaction:false\nx", "sql-migrate": "-- +migrate Up notransaction\nx"} {
		if !Combine([]File{{"a.sql", sql}}).NoTransaction {
			t.Errorf("%s: the transaction stays", name)
		}
	}
}

func TestDescribe(t *testing.T) {
	report := &rehearsal.Report{
		Verdict: rehearsal.VerdictDangerous,
		Findings: []rehearsal.Finding{
			{Level: "dangerous", Statement: 1, Text: "Stops <b>|orders| @asha"}, {Level: "note", Statement: 1, Text: "n"}, {Level: "risky", Text: "all"},
		},
		Statements: []rehearsal.StatementReport{{Line: 4}},
		Requests:   []rehearsal.RequestReport{{SlowestMs: 1840}},
		Safer:      &rehearsal.Safer{SQL: "SELECT '```';\n"},
	}
	r := &rehearsal.Rehearsal{ID: "r1", Status: rehearsal.Finished, Verdict: rehearsal.VerdictDangerous}
	safer := &rehearsal.Rehearsal{ID: "r2", Status: rehearsal.Finished}
	c := Check{Sections: []Section{{"a.sql", 2}}, Connection: project.Connection{FailDangerous: true}}

	got := c.Describe(Outcome{r, report, safer, &rehearsal.Report{Verdict: rehearsal.VerdictSafe}}, "https://r.example/")
	if got.Conclusion != Failure || got.Title != "Dangerous: Stops <b>|orders| @asha" || got.URL != "https://r.example/rehearsals/r1" {
		t.Errorf("result = %+v", got)
	}
	if len(got.Remarks) != 1 || got.Remarks[0] != (Remark{"a.sql", 3, true, "Dangerous", "Stops <b>|orders| @asha"}) {
		t.Errorf("remarks = %+v", got.Remarks)
	}
	for _, want := range []string{"| Dangerous | `a.sql`, line 3 | Stops &lt;b>\\|orders\\| @\u200basha |", "| Risky | Everything | all |", "**Safe**", "took 1.8 s"} {
		if !strings.Contains(got.Summary, want) {
			t.Errorf("the summary has no %q:\n%s", want, got.Summary)
		}
	}
	if !strings.HasSuffix(got.Text, "````sql\nSELECT '```';\n````") {
		t.Errorf("text = %s", got.Text)
	}

	several := Check{Sections: []Section{{"db/a.sql", 2}, {"db/b.sql", 6}}, Problem: "It fails: line 7: no_column"}
	if got := several.Describe(Outcome{}, ""); got.Summary != `It fails: b.sql, line 2: no\_column` {
		t.Errorf("summary = %s", got.Summary)
	}

	c.Connection.FailDangerous = false
	finished := func(v rehearsal.Verdict) Outcome {
		return Outcome{Rehearsal: &rehearsal.Rehearsal{ID: "r1", Status: rehearsal.Finished, Verdict: v}, Report: &rehearsal.Report{Verdict: v}}
	}
	status := func(s rehearsal.Status) Outcome {
		return Outcome{Rehearsal: &rehearsal.Rehearsal{ID: "r1", Status: s}}
	}
	for name, tc := range map[string]struct {
		o    Outcome
		want Conclusion
	}{
		"dangerous": {finished("dangerous"), Neutral}, "risky": {finished("risky"), Neutral}, "safe": {finished("safe"), Success},
		"queued": {status("queued"), Waiting}, "running": {status("running"), InProgress}, "failed": {status("failed"), Neutral},
		"cancelled": {status("cancelled"), Cancelled}, "nothing": {Outcome{}, Skipped},
	} {
		if got := c.Describe(tc.o, "http://localhost:5173"); got.Conclusion != tc.want || got.URL != "" || got.Title == "" || got.Summary == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
