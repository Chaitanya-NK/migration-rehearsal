package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/aws"
)

type fakeStore struct {
	saved []string
	all   []aws.Backup
}

func (f *fakeStore) Save(_ context.Context, dump io.ReadSeeker) error {
	text, err := io.ReadAll(dump)
	f.saved = append(f.saved, string(text))
	return err
}
func (f *fakeStore) List(context.Context) ([]aws.Backup, error) { return f.all, nil }
func (f *fakeStore) Load(_ context.Context, b aws.Backup, w io.Writer) error {
	_, err := io.WriteString(w, b.ID)
	return err
}

func TestCreate(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	s, out := &fakeStore{}, &bytes.Buffer{}
	if err := run(t.Context(), s, []string{"create", "--", "printf", "PGDMP data"}, out); err != nil {
		t.Fatal(err)
	}
	if len(s.saved) != 1 || s.saved[0] != "PGDMP data" || !strings.Contains(out.String(), "1 kB") {
		t.Errorf("saved %q, and said %q", s.saved, out)
	}
	for name, command := range map[string][]string{
		"it stops in the middle": {"sh", "-c", "printf 'PGDMP da'; exit 1"},
		"it writes nothing":      {"true"},
		"it writes an error":     {"echo", "no such database"},
		"there is no command":    {"/missing"},
	} {
		if err := run(t.Context(), s, append([]string{"create", "--"}, command...), out); err == nil || len(s.saved) != 1 {
			t.Errorf("%s: error %v, and %d backups", name, err, len(s.saved))
		}
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("it left %d files behind", len(left))
	}
}

func TestRestore(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	day := time.Date(2026, 12, 27, 10, 46, 5, 0, time.UTC)
	s := &fakeStore{all: []aws.Backup{{ID: "PGDMP new", Made: day, Size: 3 << 20}, {ID: "PGDMP old", Made: day.AddDate(0, 0, -1), Size: 10}}}
	out := &bytes.Buffer{}
	if err := run(t.Context(), s, []string{"list"}, out); err != nil || out.String() != "2026-12-27T10:46:05Z  3.0 MB\n2026-12-26T10:46:05Z  1 kB\n" {
		t.Errorf("list = %q, %v", out, err)
	}
	target := filepath.Join(t.TempDir(), "restored")
	for name, want := range map[string]string{"latest": "PGDMP new", "2026-12-26T10:46:05Z": "PGDMP old"} {
		if err := run(t.Context(), s, []string{"restore", name, "--", "sh", "-c", "cat > " + target}, out); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(target); string(got) != want {
			t.Errorf("%s gave %q", name, got)
		}
	}
	for _, args := range [][]string{{"restore", "2020-01-01T00:00:00Z", "--", "cat"}, {"restore", "latest", "--", "false"}, {"restore", "latest"}, {"delete"}} {
		if err := run(t.Context(), s, args, out); err == nil {
			t.Errorf("%q works", args)
		}
	}
}
