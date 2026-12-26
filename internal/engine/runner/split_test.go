package runner

import (
	"slices"
	"strings"
	"testing"
)

func TestSplit(t *testing.T) {
	cases := map[string]struct {
		file string
		want []string
	}{
		"simple":            {"SELECT 1;\nSELECT 2", []string{"SELECT 1", "SELECT 2"}},
		"empty ones":        {";; SELECT 1;;\n-- the end;\n", []string{"SELECT 1"}},
		"strings":           {`SELECT 'a;''b;', ";"; SELECT E'\';'; SELECT 2`, []string{`SELECT 'a;''b;', ";"`, `SELECT E'\';'`, "SELECT 2"}},
		"comments":          {"/* a; /* b; */ c; */ SELECT 1 -- d;\n + 1; SELECT 2", []string{"SELECT 1 -- d;\n + 1", "SELECT 2"}},
		"function":          {"DO $$ BEGIN; END $$; DO $a$ $$;$$ $a$; SELECT a$b$c", []string{"DO $$ BEGIN; END $$", "DO $a$ $$;$$ $a$", "SELECT a$b$c"}},
		"standard function": {"CREATE FUNCTION f() RETURNS int BEGIN ATOMIC SELECT CASE WHEN true THEN 1 END; SELECT 2; END; SELECT 3", []string{"CREATE FUNCTION f() RETURNS int BEGIN ATOMIC SELECT CASE WHEN true THEN 1 END; SELECT 2; END", "SELECT 3"}},
		"rule":              {"CREATE RULE r AS ON DELETE TO t DO (SELECT 1; SELECT 2); SELECT 3", []string{"CREATE RULE r AS ON DELETE TO t DO (SELECT 1; SELECT 2)", "SELECT 3"}},
		"transaction":       {"BEGIN; SELECT 1; END; SELECT 2", []string{"BEGIN", "SELECT 1", "END", "SELECT 2"}},
		"goose":             {"-- +goose Up\nSELECT 1;\n-- +goose Down\nDROP TABLE users;", []string{"SELECT 1"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			statements, err := Split(c.file)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, s := range statements {
				got = append(got, s.SQL)
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestSplitFindsLines(t *testing.T) {
	got, err := Split("-- first\n\nSELECT\n1;\n\n  SELECT 2;")
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Line != 3 || got[1].Line != 6 {
		t.Errorf("lines %d and %d, want 3 and 6", got[0].Line, got[1].Line)
	}
}

func TestSplitExplainsProblems(t *testing.T) {
	for file, want := range map[string]string{
		"-- nothing here":        "no statements",
		"SELECT 1;\nSELECT 'oh":  "line 2: this string never ends",
		"SELECT $x$ oh $y$":      "never ends",
		"/* /* */ SELECT 1":      "comment never ends",
		"SELECT 1;\n\\set a 'b'": "line 2: commands of psql",
	} {
		if _, err := Split(file); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Split(%q) = %v, want %q", file, err, want)
		}
	}
}
