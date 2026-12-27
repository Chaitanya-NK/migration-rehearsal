package integration

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

func invite(t *testing.T, owner *apiclient.ClientWithResponses, role apiclient.Role, login string) (secret string, id uuid.UUID) {
	t.Helper()
	res, err := owner.InviteWithResponse(t.Context(), apiclient.NewInvitation{Role: role, Login: &login})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("invite: %v, %s", err, res.Body)
	}
	secret, ok := strings.CutPrefix(res.JSON201.Url, "https://r.example/invite/")
	if !ok || len(secret) < 26 {
		t.Fatalf("url = %s", res.JSON201.Url)
	}
	return secret, res.JSON201.Invitation.Id
}

// closed lets nobody in without an invitation.
func closed(pool *pgxpool.Pool) app.Accounts {
	uc := newAccounts(pool)
	uc.Allowed = []string{"nobody"}
	return uc
}

func me(t *testing.T, client *apiclient.ClientWithResponses) apiclient.Me {
	t.Helper()
	res, err := client.GetMeWithResponse(t.Context())
	if err != nil || res.JSON200 == nil {
		t.Fatalf("me: %v, %s", err, res.Body)
	}
	return *res.JSON200
}

func status(t *testing.T, what string, got interface{ StatusCode() int }, err error, want int) {
	t.Helper()
	if err != nil || got.StatusCode() != want {
		t.Errorf("%s = %d, %v; want %d", what, got.StatusCode(), err, want)
	}
}

func TestInvitationFromLinkToLeaving(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx, uc := t.Context(), closed(pool)
	p := newProject(t, owner, "storefront")
	tom := account.Profile{GitHubID: 5, Login: "tom", Name: "Tom Becker"}
	if _, _, err := uc.SignIn(ctx, tom, ""); err == nil {
		t.Fatal("tom got in without an invitation")
	}
	secret, _ := invite(t, owner, "member", " @Tom ")

	stranger, err := apiclient.NewClientWithResponses(address.URL)
	if err != nil {
		t.Fatal(err)
	}
	look, err := stranger.LookAtInvitationWithResponse(ctx, apiclient.LookAtInvitationJSONRequestBody{Token: secret})
	if err != nil || look.JSON200 == nil || look.JSON200.Role != "member" || *look.JSON200.Login != "Tom" || *look.JSON200.InvitedBy != "Local developer" || look.JSON200.Team == "" {
		t.Errorf("look: %v, %s", err, look.Body)
	}
	bad, err := stranger.LookAtInvitationWithResponse(ctx, apiclient.LookAtInvitationJSONRequestBody{Token: "guess"})
	status(t, "a guess", bad, err, http.StatusNotFound)
	open, err := stranger.GetTeamWithResponse(ctx)
	status(t, "the team without an account", open, err, http.StatusUnauthorized)

	token, joined, err := uc.SignIn(ctx, tom, secret)
	if err != nil || !joined {
		t.Fatalf("SignIn() = %t, %v", joined, err)
	}
	member := clientWithToken(t, address, token)
	if who := me(t, member); who.Role != "member" || who.Organization.Id != me(t, owner).Organization.Id || len(who.Teams) != 1 {
		t.Errorf("tom is %+v", who)
	}
	see, err := member.GetProjectWithResponse(ctx, p.Id)
	status(t, "tom looks at a project", see, err, http.StatusOK)
	again, err := stranger.LookAtInvitationWithResponse(ctx, apiclient.LookAtInvitationJSONRequestBody{Token: secret})
	status(t, "the link after its use", again, err, http.StatusNotFound)
	created, err := member.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "a member starts a rehearsal", created, err, http.StatusCreated)

	// A member manages nobody.
	ownerID, tomID := me(t, owner).User.Id, me(t, member).User.Id
	r1, err := member.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "owner"})
	status(t, "a member invites", r1, err, http.StatusForbidden)
	r2, err := member.ChangeRoleWithResponse(ctx, tomID, apiclient.ChangeRoleJSONRequestBody{Role: "owner"})
	status(t, "a member promotes himself", r2, err, http.StatusForbidden)
	r3, err := member.RemoveMemberWithResponse(ctx, ownerID)
	status(t, "a member removes the owner", r3, err, http.StatusForbidden)

	_, waiting := invite(t, owner, "viewer", "")
	team, err := owner.GetTeamWithResponse(ctx)
	if err != nil || team.JSON200 == nil || len(team.JSON200.Members) != 2 || len(team.JSON200.Invitations) != 1 ||
		team.JSON200.Members[1].User.Name != "Tom Becker" || team.JSON200.Members[1].Rehearsals != 1 || team.JSON200.Members[1].ActiveAt == nil {
		t.Errorf("team: %v, %s", err, team.Body)
	}
	if theirs, err := member.GetTeamWithResponse(ctx); err != nil || len(theirs.JSON200.Members) != 2 || len(theirs.JSON200.Invitations) != 0 {
		t.Errorf("a member sees %s, %v", theirs.Body, err)
	}
	r4, err := member.RevokeInvitationWithResponse(ctx, waiting)
	status(t, "a member revokes", r4, err, http.StatusForbidden)
	r5, err := owner.RevokeInvitationWithResponse(ctx, waiting)
	status(t, "the owner revokes", r5, err, http.StatusNoContent)
	r6, err := owner.RevokeInvitationWithResponse(ctx, waiting)
	status(t, "the owner revokes twice", r6, err, http.StatusNotFound)

	// The last owner has to stay.
	r7, err := owner.RemoveMemberWithResponse(ctx, ownerID)
	status(t, "the last owner leaves", r7, err, http.StatusConflict)
	r8, err := owner.ChangeRoleWithResponse(ctx, ownerID, apiclient.ChangeRoleJSONRequestBody{Role: "viewer"})
	status(t, "the last owner steps down", r8, err, http.StatusConflict)
	r9, err := owner.ChangeRoleWithResponse(ctx, tomID, apiclient.ChangeRoleJSONRequestBody{Role: "king"})
	status(t, "an unknown role", r9, err, http.StatusBadRequest)

	// A role counts at once, without a new sign-in.
	r10, err := owner.ChangeRoleWithResponse(ctx, tomID, apiclient.ChangeRoleJSONRequestBody{Role: "viewer"})
	status(t, "tom becomes a viewer", r10, err, http.StatusNoContent)
	refused, err := member.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: "n", MigrationSql: "SELECT 1", ProjectId: &p.Id})
	status(t, "a viewer starts a rehearsal", refused, err, http.StatusForbidden)

	if _, _, err := uc.SignIn(ctx, tom, ""); err != nil {
		t.Errorf("tom cannot come back: %v", err)
	}
	r11, err := member.RemoveMemberWithResponse(ctx, tomID)
	status(t, "tom leaves", r11, err, http.StatusNoContent)
	out, err := member.GetProjectWithResponse(ctx, p.Id)
	status(t, "tom looks again", out, err, http.StatusUnauthorized)
	if _, _, err := uc.SignIn(ctx, tom, ""); err == nil {
		t.Error("tom can still sign in")
	}
	r12, err := owner.RemoveMemberWithResponse(ctx, tomID)
	status(t, "removing somebody who has left", r12, err, http.StatusNotFound)
}

func TestSomebodyInTwoTeams(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx := t.Context()
	newProject(t, owner, "storefront")
	mei := account.Profile{GitHubID: 6, Login: "mei"}
	token, _, err := newAccounts(pool).SignIn(ctx, mei, "")
	if err != nil {
		t.Fatal(err)
	}
	client := clientWithToken(t, address, token)
	home := me(t, client).Organization

	forTom, _ := invite(t, owner, "member", "tom")
	wrong, err := client.AcceptInvitationWithResponse(ctx, apiclient.AcceptInvitationJSONRequestBody{Token: forTom})
	status(t, "mei uses the link of tom", wrong, err, http.StatusForbidden)
	secret, _ := invite(t, owner, "viewer", "")
	ok, err := client.AcceptInvitationWithResponse(ctx, apiclient.AcceptInvitationJSONRequestBody{Token: secret})
	status(t, "mei joins", ok, err, http.StatusNoContent)
	if who := me(t, client); who.Organization.Id == home.Id || who.Role != "viewer" || len(who.Teams) != 2 {
		t.Errorf("after joining, mei is %+v", who)
	}
	// Another link must not change what she may do, and stays for somebody else.
	second, _ := invite(t, owner, "owner", "")
	ok, err = client.AcceptInvitationWithResponse(ctx, apiclient.AcceptInvitationJSONRequestBody{Token: second})
	status(t, "mei joins again", ok, err, http.StatusNoContent)
	left, err := client.LookAtInvitationWithResponse(ctx, apiclient.LookAtInvitationJSONRequestBody{Token: second})
	status(t, "the second link", left, err, http.StatusOK)
	if who := me(t, client); who.Role != "viewer" {
		t.Errorf("a second link made mei %s", who.Role)
	}

	phone, _, err := newAccounts(pool).SignIn(ctx, mei, "")
	if err != nil {
		t.Fatal(err)
	}
	onPhone := clientWithToken(t, address, phone)
	if who := me(t, onPhone); who.Organization.Id == home.Id {
		t.Error("the phone did not start where she worked last")
	}
	move, err := client.SwitchTeamWithResponse(ctx, apiclient.SwitchTeamJSONRequestBody{Id: home.Id})
	status(t, "mei goes home", move, err, http.StatusNoContent)
	if a, b := me(t, client), me(t, onPhone); a.Organization.Id != home.Id || a.Role != "owner" || b.Organization.Id == home.Id {
		t.Errorf("laptop %+v, phone %+v", a, b)
	}
	if list, err := client.ListProjectsWithResponse(ctx); err != nil || len(list.JSON200.Items) != 0 {
		t.Errorf("at home, she sees %s, %v", list.Body, err)
	}
	nowhere, err := client.SwitchTeamWithResponse(ctx, apiclient.SwitchTeamJSONRequestBody{Id: uuid.New()})
	status(t, "an unknown team", nowhere, err, http.StatusNotFound)
	// Without the team, her phone falls back to her own.
	removed, err := owner.RemoveMemberWithResponse(ctx, me(t, client).User.Id)
	status(t, "the owner removes mei", removed, err, http.StatusNoContent)
	if who := me(t, onPhone); who.Organization.Id != home.Id {
		t.Errorf("the phone is still in %+v", who)
	}
}

func TestTeamRaces(t *testing.T) {
	owner, _, pool := newAPI(t)
	ctx, uc, store := t.Context(), closed(pool), postgres.NewAccounts(pool)
	secret, _ := invite(t, owner, "owner", "")
	errs := make(chan error)
	for i := range 8 {
		go func() {
			_, _, err := uc.SignIn(ctx, account.Profile{GitHubID: int64(100 + i), Login: "x"}, secret)
			errs <- err
		}()
	}
	in := 0
	for range 8 {
		if err := <-errs; err == nil {
			in++
		} else if !errors.Is(err, app.ErrInvitation) {
			t.Errorf("SignIn() = %v", err)
		}
	}
	org := me(t, owner).Organization.Id.String()
	members, err := store.Members(ctx, org)
	if err != nil || in != 1 || len(members) != 2 {
		t.Fatalf("%d people used one link, and the team has %d, %v", in, len(members), err)
	}
	var users int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil || users != 2 {
		t.Errorf("%d users, %v; those who came too late must not be saved", users, err)
	}

	for _, m := range members { // both owners remove each other
		go func() { errs <- store.Remove(ctx, org, m.User.ID) }()
	}
	a, b := <-errs, <-errs
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), app.ErrLastOwner) {
		t.Errorf("Remove() = %v and %v, want exactly one to work", a, b)
	}

	late := app.Teams{Store: store, Now: func() time.Time { return time.Now().Add(account.InvitationLength + time.Minute) }}
	teams := app.Teams{Store: store, Now: time.Now, NewID: uuid.NewString}
	_, url, err := teams.Invite(ctx, account.Identity{Role: account.Owner, Organization: account.Organization{ID: org}}, account.Viewer, "", "")
	if err != nil {
		t.Fatal(err)
	}
	secret = strings.TrimPrefix(url, "/invite/")
	if _, err := teams.Look(ctx, secret); err != nil {
		t.Errorf("a new link: %v", err)
	}
	if _, err := late.Look(ctx, secret); !errors.Is(err, app.ErrInvitation) {
		t.Errorf("after a week: %v", err)
	}
}

func TestTeamSettings(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx := t.Context()
	p := newProject(t, owner, "storefront")
	secret, _ := invite(t, owner, "member", "")
	token, _, err := newAccounts(pool).SignIn(ctx, account.Profile{GitHubID: 6, Login: "mei"}, secret)
	if err != nil {
		t.Fatal(err)
	}
	member := clientWithToken(t, address, token)

	changed, err := owner.ChangeTeamSettingsWithResponse(ctx, apiclient.TeamSettingsChange{Name: ptr(" Northwind ")})
	if err != nil || changed.JSON200 == nil || changed.JSON200.Name != "Northwind" || changed.JSON200.KeepMonths != 12 || me(t, member).Organization.Name != "Northwind" {
		t.Errorf("rename: %v, %s", err, changed.Body)
	}
	for name, change := range map[string]apiclient.TeamSettingsChange{"no name": {Name: ptr(" ")}, "too short": {KeepMonths: ptr(2)}, "too long": {KeepMonths: ptr(61)}} {
		bad, err := owner.ChangeTeamSettingsWithResponse(ctx, change)
		status(t, name, bad, err, http.StatusBadRequest)
	}
	r1, err := member.ChangeTeamSettingsWithResponse(ctx, apiclient.TeamSettingsChange{Name: ptr("mine")})
	status(t, "a member renames", r1, err, http.StatusForbidden)
	r2, err := member.DeleteTeamWithResponse(ctx, apiclient.DeleteTeamJSONRequestBody{Name: "Northwind"})
	status(t, "a member deletes the team", r2, err, http.StatusForbidden)

	// Four months ago: one is over, with a safer version, and one still runs.
	create := func(name string) uuid.UUID {
		t.Helper()
		res, err := owner.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: name, MigrationSql: "SELECT 1", ProjectId: &p.Id})
		status(t, "create", res, err, http.StatusCreated)
		return res.JSON201.Id
	}
	old, running, fresh := create("old"), create("running"), create("fresh")
	for _, sql := range []string{
		"UPDATE rehearsals SET created_at = now() - interval '4 months' WHERE name <> 'fresh'",
		"UPDATE rehearsals SET status = 'finished' WHERE name <> 'running'",
		"INSERT INTO rehearsals (id, name, status, schema_sql, migration_sql, postgres_version, table_rows, traffic_rate, one_transaction, created_at, safer_of, org_id) " +
			"SELECT gen_random_uuid(), name, status, schema_sql, migration_sql, postgres_version, table_rows, traffic_rate, one_transaction, now(), id, org_id FROM rehearsals WHERE name = 'old'",
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	cleaner := app.Cleaner{DeleteOld: postgres.NewRehearsals(pool).DeleteOld, Now: time.Now}
	if n, err := cleaner.Clean(ctx); err != nil || n != 0 {
		t.Errorf("with 12 months, it deleted %d, %v", n, err)
	}
	r3, err := owner.ChangeTeamSettingsWithResponse(ctx, apiclient.TeamSettingsChange{KeepMonths: ptr(3)})
	status(t, "keep less", r3, err, http.StatusOK)
	if n, err := cleaner.Clean(ctx); err != nil || n != 1 {
		t.Errorf("with 3 months, it deleted %d, %v", n, err)
	}
	for id, want := range map[uuid.UUID]int{old: http.StatusNotFound, running: http.StatusOK, fresh: http.StatusOK} {
		got, err := owner.GetRehearsalWithResponse(ctx, id)
		status(t, "after cleaning, "+id.String(), got, err, want)
	}
	log, err := owner.ListAuditEventsWithResponse(ctx, &apiclient.ListAuditEventsParams{Search: ptr("settings")})
	if err != nil || len(log.JSON200.Items) != 2 || log.JSON200.Items[0].Target != "Northwind: keep reports for 3 months" || !strings.HasPrefix(log.JSON200.Items[1].Target, "Northwind: was called ") {
		t.Errorf("log: %v, %s", err, log.Body)
	}

	r4, err := owner.DeleteTeamWithResponse(ctx, apiclient.DeleteTeamJSONRequestBody{Name: "northwind"})
	status(t, "deleting with a wrong name", r4, err, http.StatusBadRequest)
	r5, err := owner.DeleteTeamWithResponse(ctx, apiclient.DeleteTeamJSONRequestBody{Name: "Northwind"})
	status(t, "deleting the team", r5, err, http.StatusNoContent)
	r6, err := member.GetMeWithResponse(ctx)
	status(t, "a member afterwards", r6, err, http.StatusUnauthorized)
	var left int
	err = pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM rehearsals) + (SELECT count(*) FROM projects) + (SELECT count(*) FROM audit_events) + (SELECT count(*) FROM rehearsal_jobs)").Scan(&left)
	if err != nil || left != 0 {
		t.Errorf("%d rows are left, %v", left, err)
	}
}
