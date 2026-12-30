package app_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

var owner = account.Identity{User: account.User{ID: "u1"}, Organization: account.Organization{ID: "o1"}, Role: account.Owner}

// fakeRehearsals keeps rehearsals in memory, oldest first.
type fakeRehearsals struct {
	saved  []rehearsal.Rehearsal
	events []rehearsal.Event
	report *rehearsal.Report
}

func (f *fakeRehearsals) Create(_ context.Context, r rehearsal.Rehearsal) error {
	f.saved = append(f.saved, r)
	return nil
}

func (f *fakeRehearsals) Get(_ context.Context, orgID, id string) (*rehearsal.Rehearsal, error) {
	for _, r := range f.saved {
		if r.ID == id && r.OrgID == orgID {
			for _, other := range f.saved {
				if other.SaferOf == id {
					r.SaferID = other.ID
				}
			}
			return &r, nil
		}
	}
	return nil, nil //nolint:nilnil // documented on the port
}

func (f *fakeRehearsals) List(_ context.Context, _ string, filter rehearsal.Filter, limit int) ([]rehearsal.Rehearsal, error) {
	var out []rehearsal.Rehearsal
	for _, r := range slices.Backward(f.saved) {
		if (filter.Before == "" || r.ID < filter.Before) && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeRehearsals) Cancel(_ context.Context, orgID, id string) (bool, error) {
	for i, r := range f.saved {
		if r.ID == id && r.OrgID == orgID && r.Status == rehearsal.Queued {
			f.saved[i].Status = rehearsal.Cancelled
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRehearsals) Stats(_ context.Context, _ string, since time.Time, days int) (rehearsal.Stats, error) {
	return rehearsal.Stats{LongestWaitName: since.Format(time.DateOnly), Total: days}, nil
}

func (f *fakeRehearsals) Status(_ context.Context, orgID, id string) (rehearsal.Status, error) {
	for _, r := range f.saved {
		if r.ID == id && r.OrgID == orgID {
			return r.Status, nil
		}
	}
	return "", nil
}

func (f *fakeRehearsals) Events(_ context.Context, _ string, after int64) ([]rehearsal.Event, error) {
	return f.events[after:], nil // event n is at position n-1
}

func (f *fakeRehearsals) Report(context.Context, string, string) (*rehearsal.Report, error) {
	return f.report, nil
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

func spec(migration string) app.Request {
	return app.Request{Name: " Add an index ", SchemaSQL: "CREATE TABLE a ()", MigrationSQL: migration}
}

func TestCreateRehearsal(t *testing.T) {
	uc, store := newRehearsals()
	got, err := uc.Create(t.Context(), owner, spec("DROP TABLE a"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "id-001" || got.Name != "Add an index" || got.Status != rehearsal.Queued || got.OrgID != "o1" || got.CreatedBy != "u1" || !got.CreatedAt.Equal(now) {
		t.Fatalf("Create() = %+v", got)
	}
	if found, err := uc.Get(t.Context(), owner, got.ID); err != nil || !reflect.DeepEqual(found, got) {
		t.Fatalf("Get() = %+v, %v; want what Create returned", found, err)
	}

	for sql, code := range map[string]string{"": "invalid_rehearsal", "broken": "invalid_migration"} {
		_, err := uc.Create(t.Context(), owner, spec(sql))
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
	if _, err := uc.Get(t.Context(), owner, "nope"); apperr.From(err).Kind != apperr.KindNotFound {
		t.Fatalf("Get() = %v, want not found", err)
	}
	if _, err := uc.Report(t.Context(), owner, "nope"); apperr.From(err).Code != "report_not_found" {
		t.Fatalf("Report() = %v, want not found", err)
	}
}

func TestListRehearsalsInPages(t *testing.T) {
	uc, _ := newRehearsals()
	for range 5 {
		if _, err := uc.Create(t.Context(), owner, spec("DROP TABLE a")); err != nil {
			t.Fatal(err)
		}
	}
	var pages []string
	for before := ""; ; {
		page, err := uc.List(t.Context(), owner, rehearsal.Filter{Before: before}, 2)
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
	if page, err := uc.List(t.Context(), owner, rehearsal.Filter{}, 5); err != nil || page.Next != "" || len(page.Items) != 5 {
		t.Errorf("List(5) = %d items, next %q, %v", len(page.Items), page.Next, err)
	}
}

func TestCancelRehearsal(t *testing.T) {
	uc, store := newRehearsals()
	r, err := uc.Create(t.Context(), owner, spec("DROP TABLE a"))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time must be harmless
		if got, err := uc.Cancel(t.Context(), owner, r.ID); err != nil || got.Status != rehearsal.Cancelled {
			t.Fatalf("Cancel() = %+v, %v", got, err)
		}
	}
	store.saved[0].Status = rehearsal.Finished
	for id, code := range map[string]string{r.ID: "rehearsal_over", "nope": "rehearsal_not_found"} {
		if _, err := uc.Cancel(t.Context(), owner, id); apperr.From(err).Code != code {
			t.Errorf("Cancel(%s) = %v, want %s", id, err, code)
		}
	}
}

func TestCreateSafer(t *testing.T) {
	uc, store := newRehearsals()
	in := spec("DROP TABLE a")
	in.Settings = func(s *rehearsal.Settings) { s.OneTransaction, s.Rows = true, 7 }
	original, err := uc.Create(t.Context(), owner, in)
	if err != nil {
		t.Fatal(err)
	}
	fails := func(id, code string) {
		t.Helper()
		if _, err := uc.CreateSafer(t.Context(), owner, id); apperr.From(err).Code != code {
			t.Errorf("CreateSafer(%s) = %v, want %s", id, err, code)
		}
	}
	fails("nope", "rehearsal_not_found")
	fails(original.ID, "report_not_found")
	store.report = &rehearsal.Report{Verdict: rehearsal.VerdictSafe}
	fails(original.ID, "no_safer_version")
	store.report.Safer = &rehearsal.Safer{Advice: []rehearsal.Note{{Text: "Think."}}}
	fails(original.ID, "no_safer_version")

	store.report.Safer.SQL = "better"
	first, err := uc.CreateSafer(t.Context(), owner, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	set := first.Settings
	if first.SaferOf != original.ID || first.MigrationSQL != "better" || first.SchemaSQL != original.SchemaSQL || first.Status != rehearsal.Queued ||
		set.Rows != 7 || set.OneTransaction || set.Safer {
		t.Errorf("CreateSafer() = %+v", first)
	}
	if again, err := uc.CreateSafer(t.Context(), owner, original.ID); err != nil || again.ID != first.ID {
		t.Errorf("the second time, CreateSafer() = %+v, %v", again, err)
	}
	fails(first.ID, "no_safer_version") // we do not improve our own version again

	if _, err := uc.Cancel(t.Context(), owner, first.ID); err != nil {
		t.Fatal(err)
	}
	if next, err := uc.CreateSafer(t.Context(), owner, original.ID); err != nil || next.ID == first.ID {
		t.Errorf("after a cancelled one, CreateSafer() = %+v, %v", next, err)
	}
}

func TestWatchRehearsal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		uc, store := newRehearsals()
		r, err := uc.Create(t.Context(), owner, spec("DROP TABLE a"))
		if err != nil {
			t.Fatal(err)
		}
		store.events = []rehearsal.Event{{ID: 1}, {ID: 2}}
		looks := 0
		var got []int64
		status, err := uc.Watch(t.Context(), owner, r.ID, 1, func(events []rehearsal.Event) error {
			for _, e := range events {
				got = append(got, e.ID)
			}
			switch looks++; looks {
			case 2:
				store.events = append(store.events, rehearsal.Event{ID: 3})
			case 4: // the last event and the end come together
				store.events = append(store.events, rehearsal.Event{ID: 4})
				store.saved[0].Status = rehearsal.Finished
			}
			return nil
		})
		if err != nil || status != rehearsal.Finished || looks != 5 || !slices.Equal(got, []int64{2, 3, 4}) {
			t.Errorf("Watch() = %s, %v after %d looks, with events %v", status, err, looks, got)
		}

		if _, err := uc.Watch(t.Context(), owner, "nope", 0, nil); apperr.From(err).Code != "rehearsal_not_found" {
			t.Errorf("Watch(nope) = %v", err)
		}
		store.saved[0].Status = rehearsal.Running
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if _, err := uc.Watch(ctx, owner, r.ID, 4, func([]rehearsal.Event) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Watch() = %v, want it to end with the context", err)
		}
	})
}

func TestStatsCoverThirtyDaysWithToday(t *testing.T) {
	uc, _ := newRehearsals()
	// Today is 25 December, so the first of 30 days is 26 November.
	if got, err := uc.Stats(t.Context(), owner); err != nil || got.LongestWaitName != "2026-11-26" || got.Total != 30 {
		t.Errorf("Stats() = %+v, %v", got, err)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	uc, store := newRehearsals()
	r, err := uc.Create(t.Context(), owner, spec("DROP TABLE a"))
	if err != nil {
		t.Fatal(err)
	}
	viewer := owner
	viewer.Role = account.Viewer
	if _, err := uc.Get(t.Context(), viewer, r.ID); err != nil {
		t.Errorf("a viewer cannot look: %v", err)
	}
	_, create := uc.Create(t.Context(), viewer, spec("DROP TABLE a"))
	_, cancel := uc.Cancel(t.Context(), viewer, r.ID)
	_, safer := uc.CreateSafer(t.Context(), viewer, r.ID)
	for what, err := range map[string]error{"Create": create, "Cancel": cancel, "CreateSafer": safer} {
		if apperr.From(err).Kind != apperr.KindForbidden {
			t.Errorf("%s() by a viewer = %v", what, err)
		}
	}
	if len(store.saved) != 1 || store.saved[0].Status != rehearsal.Queued {
		t.Errorf("the viewer changed something: %+v", store.saved)
	}
}

func TestOnlyOwnersDeleteProjects(t *testing.T) {
	member, viewer := owner, owner
	member.Role, viewer.Role = account.Member, account.Viewer
	uc := app.Projects{} // it must refuse before it needs anything
	for _, who := range []account.Identity{member, viewer} {
		if err := uc.Delete(t.Context(), who, "p"); apperr.From(err).Kind != apperr.KindForbidden {
			t.Errorf("Delete() by a %s = %v", who.Role, err)
		}
	}
	_, create := uc.Create(t.Context(), viewer, "n", "s", rehearsal.DefaultSettings())
	_, update := uc.Update(t.Context(), viewer, "p", app.Change{})
	_, upload := uc.AddSchema(t.Context(), viewer, "p", "s")
	for what, err := range map[string]error{"Create": create, "Update": update, "AddSchema": upload} {
		if apperr.From(err).Kind != apperr.KindForbidden {
			t.Errorf("%s() by a viewer = %v", what, err)
		}
	}
}
