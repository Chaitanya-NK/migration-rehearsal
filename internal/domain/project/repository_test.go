package project

import "testing"

func TestCleanFolder(t *testing.T) {
	for in, want := range map[string]string{
		"db/migrations": "db/migrations", " /db//migrations/ ": "db/migrations", `db\migrations`: "db/migrations", "./db": "db", "": "", "/": "", ".": "",
	} {
		if got, err := CleanFolder(in); err != nil || got != want {
			t.Errorf("CleanFolder(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"../x", "a/../b", "a\nb"} {
		if got, err := CleanFolder(in); err == nil {
			t.Errorf("CleanFolder(%q) = %q", in, got)
		}
	}
}
