package integration

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

func newAccounts(pool *pgxpool.Pool) app.Accounts {
	return app.Accounts{
		Store: postgres.NewAccounts(pool), Now: time.Now, Allowed: []string{"*"},
		NewID: func() string { return uuid.Must(uuid.NewV7()).String() },
	}
}

func TestAccounts(t *testing.T) {
	pool, _ := newDatabase(t)
	ctx, uc := t.Context(), newAccounts(pool)
	signIn := func(who account.Profile) (string, account.Identity) {
		t.Helper()
		token, _, err := uc.SignIn(ctx, who, "")
		if err != nil {
			t.Fatal(err)
		}
		me, err := uc.Identify(ctx, token)
		if err != nil || me == nil {
			t.Fatalf("Identify() = %v, %v", me, err)
		}
		return token, *me
	}

	old := addRehearsal(t, pool) // from before there were accounts
	_, asha := signIn(account.Profile{GitHubID: 1, Login: "asha", Name: "Asha Rao", Email: "a@x"})
	if asha.Role != account.Owner || asha.Organization.ID != testOrg(t, pool) {
		t.Errorf("the first person did not take over the old rehearsals: %+v", asha)
	}
	_, daniel := signIn(account.Profile{GitHubID: 2, Login: "daniel"})
	if daniel.Organization.ID == asha.Organization.ID || daniel.Organization.Name != "daniel's team" || daniel.User.Name != "daniel" {
		t.Errorf("the second person got %+v", daniel)
	}
	store := postgres.NewRehearsals(pool)
	if r, err := store.Get(ctx, asha.Organization.ID, old); err != nil || r == nil {
		t.Errorf("asha cannot see the old rehearsal: %v, %v", r, err)
	}

	// The same person with a new login is still the same person.
	phone, again := signIn(account.Profile{GitHubID: 1, Login: "asha-rao", Name: "Asha"})
	if again.User.ID != asha.User.ID || again.Organization != asha.Organization || again.User.Login != "asha-rao" {
		t.Errorf("asha came back as %+v", again)
	}
	if err := uc.SignOut(ctx, phone); err != nil {
		t.Fatal(err)
	}
	if me, err := uc.Identify(ctx, phone); err != nil || me != nil {
		t.Errorf("after signing out, Identify() = %v, %v", me, err)
	}

	laptop, _ := signIn(account.Profile{GitHubID: 1, Login: "asha"})
	later := uc
	later.Now = func() time.Time { return time.Now().Add(app.SessionLength + time.Minute) }
	if me, err := later.Identify(ctx, laptop); err != nil || me != nil {
		t.Errorf("after a month, Identify() = %v, %v", me, err)
	}
	if _, _, err := later.SignIn(ctx, account.Profile{GitHubID: 2, Login: "daniel"}, ""); err != nil {
		t.Fatal(err)
	}
	var sessions int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM sessions").Scan(&sessions); err != nil || sessions != 1 {
		t.Errorf("%d sessions are left, %v; want only the new one", sessions, err)
	}
}

func TestTwoSignInsAtOnce(t *testing.T) {
	pool, _ := newDatabase(t)
	uc := newAccounts(pool)
	errs := make(chan error)
	for range 8 {
		go func() {
			_, _, err := uc.SignIn(t.Context(), account.Profile{GitHubID: 1, Login: "asha"}, "")
			errs <- err
		}()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	var organizations int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM organizations").Scan(&organizations); err != nil || organizations != 1 {
		t.Errorf("one person got %d organizations, %v", organizations, err)
	}
}

func clientWithToken(t *testing.T, address site, token string) *apiclient.ClientWithResponses {
	t.Helper()
	cookie := func(_ context.Context, r *http.Request) error {
		r.AddCookie(&http.Cookie{Name: "rehearsal", Value: token})
		return nil
	}
	client, err := apiclient.NewClientWithResponses(address.URL, apiclient.WithRequestEditorFn(cookie))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// Somebody from another team must not even learn that a rehearsal exists.
func TestTeamsCannotSeeEachOther(t *testing.T) {
	asha, address, pool := newAPI(t)
	ctx := t.Context()
	created, err := asha.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "secret", SchemaSql: ptr("CREATE TABLE a (n int)"), MigrationSql: "DROP TABLE a"})
	if err != nil || created.JSON201 == nil {
		t.Fatalf("create: %v, %s", err, created.Body)
	}
	id := created.JSON201.Id

	token, _, err := newAccounts(pool).SignIn(ctx, account.Profile{GitHubID: 9, Login: "mallory"}, "")
	if err != nil {
		t.Fatal(err)
	}
	mallory := clientWithToken(t, address, token)
	me, err := mallory.GetMeWithResponse(ctx)
	if err != nil || me.JSON200 == nil || me.JSON200.User.Login != "mallory" {
		t.Fatalf("me: %v, %s", err, me.Body)
	}

	get, _ := mallory.GetRehearsalWithResponse(ctx, id)
	report, _ := mallory.GetReportWithResponse(ctx, id)
	events, _ := mallory.WatchRehearsalWithResponse(ctx, id, nil)
	cancel, _ := mallory.CancelRehearsalWithResponse(ctx, id)
	safer, _ := mallory.RehearseSaferWithResponse(ctx, id)
	for what, status := range map[string]int{
		"get": get.StatusCode(), "report": report.StatusCode(), "events": events.StatusCode(), "cancel": cancel.StatusCode(), "safer": safer.StatusCode(),
	} {
		if status != http.StatusNotFound {
			t.Errorf("%s by another team = %d, want 404", what, status)
		}
	}
	if list, err := mallory.ListRehearsalsWithResponse(ctx, nil); err != nil || len(list.JSON200.Items) != 0 {
		t.Errorf("list by another team = %s, %v", list.Body, err)
	}
	if stats, err := mallory.GetRehearsalStatsWithResponse(ctx); err != nil || stats.JSON200.Total != 0 || stats.JSON200.PerDay[len(stats.JSON200.PerDay)-1] != 0 {
		t.Errorf("stats by another team = %s, %v", stats.Body, err)
	}
	if r, err := asha.GetRehearsalWithResponse(ctx, id); err != nil || r.JSON200 == nil || r.JSON200.Status != "queued" {
		t.Errorf("afterwards, the owner sees %s, %v", r.Body, err)
	}
}
