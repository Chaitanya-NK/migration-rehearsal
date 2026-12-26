package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

// fakeRehearsals keeps rehearsals in memory, oldest first.
type fakeRehearsals struct{ saved []rehearsal.Rehearsal }

func (f *fakeRehearsals) Create(_ context.Context, r rehearsal.Rehearsal) error {
	f.saved = append(f.saved, r)
	return nil
}

func (f *fakeRehearsals) Get(_ context.Context, id string) (*rehearsal.Rehearsal, error) {
	for _, r := range f.saved {
		if r.ID == id {
			return &r, nil
		}
	}
	return nil, nil //nolint:nilnil // documented on the port
}

func (f *fakeRehearsals) List(_ context.Context, before string, limit int) ([]rehearsal.Rehearsal, error) {
	var out []rehearsal.Rehearsal
	for _, r := range slices.Backward(f.saved) {
		if (before == "" || r.ID < before) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeRehearsals) Cancel(_ context.Context, id string) (bool, error) {
	for i, r := range f.saved {
		if r.ID == id && r.Status == rehearsal.Queued {
			f.saved[i].Status = rehearsal.Cancelled
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRehearsals) Report(context.Context, string) (*rehearsal.Report, error) {
	return nil, nil //nolint:nilnil // documented on the port
}

func newRehearsals() (app.Rehearsals, *fakeRehearsals) {
	store, n := &fakeRehearsals{}, 0
	return app.Rehearsals{
		Store: store, Now: func() time.Time { return now },
		NewID: func() string { n++; return fmt.Sprintf("id-%03d", n) },
		CheckSQL: func(sql string) error {
			if strings.Contains(sql, "broken") {
				return errors.New("line 1: this string never ends")
			}
			return nil
		},
	}, store
}

func spec(migration string) rehearsal.Spec {
	return rehearsal.Spec{Name: " Add an index ", SchemaSQL: "CREATE TABLE a ()", MigrationSQL: migration, Settings: rehearsal.DefaultSettings()}
}

func TestCreateRehearsal(t *testing.T) {
	uc, store := newRehearsals()
	got, err := uc.Create(t.Context(), spec("DROP TABLE a"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "id-001" || got.Name != "Add an index" || got.Status != rehearsal.Queued || !got.CreatedAt.Equal(now) {
		t.Fatalf("Create() = %+v", got)
	}
	if found, err := uc.Get(t.Context(), got.ID); err != nil || found != got {
		t.Fatalf("Get() = %+v, %v; want what Create returned", found, err)
	}

	for sql, code := range map[string]string{"": "invalid_rehearsal", "broken": "invalid_migration"} {
		_, err := uc.Create(t.Context(), spec(sql))
		if e := apperr.From(err); e.Kind != apperr.KindInvalid || e.Code != code {
			t.Errorf("Create(%q) = %v, want %s", sql, err, code)
		}
	}
	if len(store.saved) != 1 {
		t.Errorf("saved %d rehearsals, want only the valid one", len(store.saved))
	}
}

func TestGetUnknownRehearsal(t *testing.T) {
	uc, _ := newRehearsals()
	if _, err := uc.Get(t.Context(), "nope"); apperr.From(err).Kind != apperr.KindNotFound {
		t.Fatalf("Get() = %v, want not found", err)
	}
	if _, err := uc.Report(t.Context(), "nope"); apperr.From(err).Code != "report_not_found" {
		t.Fatalf("Report() = %v, want not found", err)
	}
}

func TestListRehearsalsInPages(t *testing.T) {
	uc, _ := newRehearsals()
	for range 5 {
		if _, err := uc.Create(t.Context(), spec("DROP TABLE a")); err != nil {
			t.Fatal(err)
		}
	}
	var pages []string
	for before := ""; ; {
		page, err := uc.List(t.Context(), before, 2)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range page.Items {
			ids = append(ids, strings.TrimPrefix(r.ID, "id-00"))
		}
		pages = append(pages, strings.Join(ids, " "))
		if before = page.Next; before == "" {
			break
		}
	}
	if got := strings.Join(pages, " | "); got != "5 4 | 3 2 | 1" {
		t.Errorf("pages = %q", got)
	}
	// Exactly one full page has no next page.
	if page, err := uc.List(t.Context(), "", 5); err != nil || page.Next != "" || len(page.Items) != 5 {
		t.Errorf("List(5) = %d items, next %q, %v", len(page.Items), page.Next, err)
	}
}

func TestCancelRehearsal(t *testing.T) {
	uc, store := newRehearsals()
	r, err := uc.Create(t.Context(), spec("DROP TABLE a"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time must be harmless
		if got, err := uc.Cancel(t.Context(), r.ID); err != nil || got.Status != rehearsal.Cancelled {
			t.Fatalf("Cancel() = %+v, %v", got, err)
		}
	}
	store.saved[0].Status = rehearsal.Finished
	for id, code := range map[string]string{r.ID: "rehearsal_over", "nope": "rehearsal_not_found"} {
		if _, err := uc.Cancel(t.Context(), id); apperr.From(err).Code != code {
			t.Errorf("Cancel(%s) = %v, want %s", id, err, code)
		}
	}
}
