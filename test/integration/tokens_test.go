package integration

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

func program(t *testing.T, address site, secret string) *apiclient.ClientWithResponses {
	t.Helper()
	client, err := apiclient.NewClientWithResponses(address.URL, apiclient.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
		r.Header.Set("Authorization", "Bearer "+secret)
		return nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func newToken(t *testing.T, client *apiclient.ClientWithResponses, name string, canRun bool) apiclient.CreatedToken {
	t.Helper()
	res, err := client.CreateTokenWithResponse(t.Context(), apiclient.NewToken{Name: name, CanRun: canRun, Days: 90})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create token: %v, %s", err, res.Body)
	}
	return *res.JSON201
}

func TestTokens(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx := t.Context()
	p := newProject(t, owner, "storefront")
	created := newToken(t, owner, "CI pipeline", true)
	if !strings.HasPrefix(created.Secret, "rhl_") || !strings.HasSuffix(created.Secret, created.Token.Hint) || len(created.Token.Hint) != 4 {
		t.Errorf("token = %+v", created)
	}
	ci := program(t, address, created.Secret)
	started, err := ci.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "from CI", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "CI starts a rehearsal", started, err, http.StatusCreated)
	uploaded, err := ci.UploadSchemaWithResponse(ctx, p.Id, apiclient.SchemaUpload{Sql: "CREATE TABLE b ()"})
	status(t, "CI uploads a schema", uploaded, err, http.StatusOK)

	// Its owner can do all of this, but the token cannot.
	r1, err := ci.CreateTokenWithResponse(ctx, apiclient.NewToken{Name: "more", CanRun: true, Days: 1})
	status(t, "a token creates a token", r1, err, http.StatusForbidden)
	r2, err := ci.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "owner"})
	status(t, "a token invites", r2, err, http.StatusForbidden)
	r3, err := ci.DeleteProjectWithResponse(ctx, p.Id)
	status(t, "a token deletes a project", r3, err, http.StatusForbidden)
	r4, err := ci.ListAuditEventsWithResponse(ctx, nil)
	status(t, "a token reads the audit log", r4, err, http.StatusForbidden)
	r5, err := ci.SwitchTeamWithResponse(ctx, apiclient.SwitchTeamJSONRequestBody{Id: uuid.New()})
	status(t, "a token switches the team", r5, err, http.StatusForbidden)
	r6, err := program(t, address, "rhl_GUESS").ListProjectsWithResponse(ctx)
	status(t, "a guess", r6, err, http.StatusUnauthorized)

	reader := program(t, address, newToken(t, owner, "export", false).Secret)
	see, err := reader.GetProjectWithResponse(ctx, p.Id)
	status(t, "a reading token reads", see, err, http.StatusOK)
	run, err := reader.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "a reading token starts a rehearsal", run, err, http.StatusForbidden)

	for name, in := range map[string]apiclient.NewToken{"no name": {Name: " ", Days: 1}, "for ever": {Name: "n", Days: 366}, "over at once": {Name: "n"}} {
		bad, err := owner.CreateTokenWithResponse(ctx, in)
		status(t, name, bad, err, http.StatusBadRequest)
	}

	// Members see and revoke only their own.
	secret, _ := invite(t, owner, "member", "")
	session, _, err := closed(pool).SignIn(ctx, account.Profile{GitHubID: 5, Login: "tom"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	tom := clientWithToken(t, address, session)
	his := newToken(t, tom, "laptop", true)
	list := func(who *apiclient.ClientWithResponses) (names []string) {
		t.Helper()
		res, err := who.ListTokensWithResponse(ctx)
		if err != nil || res.JSON200 == nil {
			t.Fatalf("list: %v, %s", err, res.Body)
		}
		for _, item := range res.JSON200.Items {
			names = append(names, item.Name)
			if item.Name == "CI pipeline" && item.UsedAt == nil {
				t.Error("the use of the token was not saved")
			}
		}
		return names
	}
	if a, b := list(owner), list(tom); !slices.Equal(a, []string{"laptop", "export", "CI pipeline"}) || !slices.Equal(b, []string{"laptop"}) {
		t.Errorf("the owner sees %q, and tom sees %q", a, b)
	}
	r7, err := tom.RevokeTokenWithResponse(ctx, created.Token.Id)
	status(t, "tom revokes the token of the owner", r7, err, http.StatusNotFound)

	// His token follows his role, and ends with his membership.
	laptop := program(t, address, his.Secret)
	r8, err := owner.ChangeRoleWithResponse(ctx, me(t, tom).User.Id, apiclient.ChangeRoleJSONRequestBody{Role: "viewer"})
	status(t, "tom becomes a viewer", r8, err, http.StatusNoContent)
	r9, err := laptop.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "his token starts a rehearsal", r9, err, http.StatusForbidden)
	r10, err := owner.RemoveMemberWithResponse(ctx, me(t, tom).User.Id)
	status(t, "tom is removed", r10, err, http.StatusNoContent)
	r11, err := laptop.ListProjectsWithResponse(ctx)
	status(t, "his token afterwards", r11, err, http.StatusUnauthorized)

	r12, err := owner.RevokeTokenWithResponse(ctx, created.Token.Id)
	status(t, "the owner revokes", r12, err, http.StatusNoContent)
	r13, err := ci.ListProjectsWithResponse(ctx)
	status(t, "a revoked token", r13, err, http.StatusUnauthorized)

	later := app.Tokens{Store: postgres.NewAccounts(pool), Now: func() time.Time { return time.Now().AddDate(0, 0, 91) }}
	export := newToken(t, owner, "old", false)
	if who, err := later.Identify(ctx, export.Secret); err != nil || who != nil {
		t.Errorf("after 91 days, Identify() = %v, %v", who, err)
	}
}

func TestAuditLog(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx := t.Context()
	p := newProject(t, owner, "storefront")
	ci := program(t, address, newToken(t, owner, "CI pipeline", true).Secret)
	started, err := ci.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "add_index", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "start", started, err, http.StatusCreated)
	for range 2 { // the second time, there is nothing to cancel
		cancelled, err := owner.CancelRehearsalWithResponse(ctx, started.JSON201.Id)
		status(t, "cancel", cancelled, err, http.StatusOK)
	}
	change := apiclient.ProjectChange{Name: ptr("shop"), Settings: &apiclient.RehearsalSettings{RiskyMs: ptr(400), OneTransaction: ptr(false)}}
	for range 2 { // the second time, nothing is different
		changed, err := owner.UpdateProjectWithResponse(ctx, p.Id, change)
		status(t, "change", changed, err, http.StatusOK)
	}
	refused, err := owner.UpdateProjectWithResponse(ctx, p.Id, apiclient.ProjectChange{Name: ptr("")})
	status(t, "a bad change", refused, err, http.StatusBadRequest)
	secret, _ := invite(t, owner, "viewer", "tom")
	accounts := closed(pool)
	accounts.Audit = app.Audit{Store: postgres.NewAudit(pool), Now: time.Now, NewID: accounts.NewID, Log: slog.New(slog.DiscardHandler)}
	session, _, err := accounts.SignIn(ctx, account.Profile{GitHubID: 5, Login: "tom", Name: "Tom"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	tom := clientWithToken(t, address, session)
	hidden, err := tom.ListAuditEventsWithResponse(ctx, nil)
	status(t, "a viewer reads the log", hidden, err, http.StatusForbidden)
	left, err := tom.RemoveMemberWithResponse(ctx, me(t, tom).User.Id)
	status(t, "tom leaves", left, err, http.StatusNoContent)
	deleted, err := owner.DeleteProjectWithResponse(ctx, p.Id)
	status(t, "delete", deleted, err, http.StatusNoContent)

	want := []string{ // newest first
		"Local developer|Deleted a project|shop",
		"Tom|Left the team|Tom",
		"Tom|Joined the team|as viewer",
		"Local developer|Invited a person|tom, as viewer",
		"Local developer|Changed a project|shop: was called storefront, risky from 400 ms, one transaction off",
		"Local developer|Cancelled a rehearsal|add_index",
		"Local developer with CI pipeline|Started a rehearsal|add_index",
		"Local developer|Created an API token|CI pipeline",
		"Local developer|Created a project|storefront",
	}
	var got []string
	var before *uuid.UUID
	for { // three on each page
		res, err := owner.ListAuditEventsWithResponse(ctx, &apiclient.ListAuditEventsParams{Before: before, Limit: ptr(3)})
		if err != nil || res.JSON200 == nil {
			t.Fatalf("list: %v, %s", err, res.Body)
		}
		for _, e := range res.JSON200.Items {
			person := e.Person
			if e.Token != nil {
				person += " with " + *e.Token
			}
			got = append(got, person+"|"+e.Action+"|"+e.Target)
		}
		if before = res.JSON200.Next; before == nil {
			break
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the log is\n%s\n\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	found, err := owner.ListAuditEventsWithResponse(ctx, &apiclient.ListAuditEventsParams{Search: ptr("ci PIPE")})
	if err != nil || found.JSON200 == nil || len(found.JSON200.Items) != 2 {
		t.Errorf("search: %v, %s", err, found.Body)
	}

	// Another team has its own log.
	other, _, err := newAccounts(pool).SignIn(ctx, account.Profile{GitHubID: 9, Login: "mallory"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if theirs, err := clientWithToken(t, address, other).ListAuditEventsWithResponse(ctx, nil); err != nil || len(theirs.JSON200.Items) != 0 {
		t.Errorf("another team sees %s, %v", theirs.Body, err)
	}
}
