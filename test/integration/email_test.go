package integration

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/message"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

type fakeMailer struct {
	broken bool
	sent   []message.Email
}

func (f *fakeMailer) Send(_ context.Context, m message.Email) error {
	if f.broken {
		return errors.New("no connection")
	}
	f.sent = append(f.sent, m)
	return nil
}

// take returns what was sent since the last time, as "address: subject".
func (f *fakeMailer) take() (out []string) {
	for _, m := range f.sent {
		out = append(out, m.To+": "+m.Subject)
	}
	slices.Sort(out)
	f.sent = nil
	return out
}

// postOffice returns a function that does everything there is to do after some time.
func postOffice(t *testing.T, pool *pgxpool.Pool, mailer app.Mailer) func(time.Duration) {
	t.Helper()
	clock := time.Now()
	p := app.Post{Store: postgres.NewMail(pool), Mailer: mailer, Site: "https://r.example", Now: func() time.Time { return clock }, Log: slog.New(slog.DiscardHandler)}
	return func(later time.Duration) {
		t.Helper()
		clock = clock.Add(later)
		for _, step := range []func(context.Context) (bool, error){p.Spread, p.Send} {
			for more, n := true, 0; more; n++ {
				var err error
				if more, err = step(t.Context()); err != nil || n > 100 {
					t.Fatalf("after %d steps: %v", n, err)
				}
			}
		}
	}
}

func rows(t *testing.T, pool *pgxpool.Pool, table string) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInvitationByEmail(t *testing.T) {
	owner, _, pool := newAPI(t)
	ctx, mailer := t.Context(), &fakeMailer{broken: true}
	work := postOffice(t, pool, mailer)
	for _, bad := range []string{"asha", "Boss <asha@x.example>", "a@x.example, b@x.example", "a@x.example\nBcc: b@x.example"} {
		res, err := owner.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "member", Email: &bad})
		status(t, "inviting "+bad, res, err, http.StatusBadRequest)
	}
	res, err := owner.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "member", Email: ptr(" asha@x.example ")})
	if err != nil || res.JSON201 == nil || *res.JSON201.Invitation.Email != "asha@x.example" {
		t.Fatalf("invite: %v, %s", err, res.Body)
	}
	work(0)
	work(30 * time.Second) // too early for another attempt
	mailer.broken = false
	work(0)
	if got := mailer.take(); len(got) != 0 {
		t.Errorf("it did not wait: %q", got)
	}
	work(time.Minute)
	if len(mailer.sent) != 1 || !strings.Contains(mailer.sent[0].Text, res.JSON201.Url) {
		t.Fatalf("sent %+v", mailer.sent)
	}
	if n := rows(t, pool, "emails"); n != 0 {
		t.Errorf("%d emails are left, with their secrets", n)
	}

	mailer.broken = true
	res, err = owner.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "member", Email: ptr("nobody@x.example")})
	status(t, "invite", res, err, http.StatusCreated)
	for range 10 {
		work(2 * time.Hour)
	}
	if n := rows(t, pool, "emails"); n != 0 {
		t.Error("it never gave up")
	}

	for n := rows(t, pool, "invitations"); n < app.MaxInvitations; n++ {
		invite(t, owner, "viewer", "")
	}
	res, err = owner.InviteWithResponse(ctx, apiclient.NewInvitation{Role: "viewer"})
	status(t, "one link too many", res, err, http.StatusConflict)
}

func TestNewsByEmail(t *testing.T) {
	owner, address, pool := newAPI(t)
	ctx, mailer := t.Context(), &fakeMailer{}
	work, jobs := postOffice(t, pool, mailer), postgres.NewJobs(pool)
	p := newProject(t, owner, "storefront")
	join := func(id int64, name, email string) *apiclient.ClientWithResponses {
		t.Helper()
		secret, _ := invite(t, owner, "member", "")
		token, _, err := newAccounts(pool).SignIn(t.Context(), account.Profile{GitHubID: id, Login: name, Email: email}, secret)
		if err != nil {
			t.Fatal(err)
		}
		return clientWithToken(t, address, token)
	}
	asha, mei := join(5, "asha", "asha@x"), join(6, "mei", "mei@x")
	join(7, "hidden", "") // an address that we may not see
	run := func(who *apiclient.ClientWithResponses, name string, end func(app.Job) error) {
		t.Helper()
		res, err := who.CreateRehearsalWithResponse(ctx, apiclient.NewRehearsal{Name: name, MigrationSql: "SELECT 1", ProjectId: &p.Id})
		status(t, "create", res, err, http.StatusCreated)
		job, err := jobs.Claim(ctx, "w", time.Minute)
		if err != nil || job == nil {
			t.Fatal(job, err)
		}
		if err := end(*job); err != nil {
			t.Fatal(err)
		}
		work(0)
	}
	finish := func(v rehearsal.Verdict) func(app.Job) error {
		return func(job app.Job) error {
			report := rehearsal.Report{Verdict: v, Findings: []rehearsal.Finding{{Text: "It stops everything."}}, Safer: &rehearsal.Safer{SQL: "SELECT 2"}}
			return jobs.Finish(ctx, job, report, job.SaferVersion(report, uuid.Must(uuid.NewV7()).String(), time.Now()))
		}
	}
	fail := func(job app.Job) error { return jobs.Fail(ctx, job, "No such type.") }
	check := func(what string, want ...string) {
		t.Helper()
		if got := mailer.take(); !slices.Equal(got, want) {
			t.Errorf("%s: sent %q, want %q", what, got, want)
		}
	}
	dropSafer := func() { // it would be the next job
		t.Helper()
		if _, err := pool.Exec(ctx, "DELETE FROM rehearsals WHERE safer_of IS NOT NULL"); err != nil {
			t.Fatal(err)
		}
	}

	run(asha, "one", finish("dangerous"))
	check("dangerous", "asha@x: one is dangerous", "mei@x: one is dangerous")
	job, err := jobs.Claim(ctx, "w", time.Minute) // the safer version
	if err != nil || job == nil || job.SaferOf == "" {
		t.Fatal(job, err)
	}
	if err := jobs.Finish(ctx, *job, rehearsal.Report{Verdict: "dangerous"}, nil); err != nil {
		t.Fatal(err)
	}
	work(0)
	check("a safer version")
	run(asha, "two", finish("safe"))
	dropSafer()
	check("safe")
	run(asha, "three", fail)
	check("failed")

	set := func(who *apiclient.ClientWithResponses, change apiclient.NotificationsChange) apiclient.Notifications {
		t.Helper()
		res, err := who.ChangeNotificationsWithResponse(ctx, change)
		if err != nil || res.JSON200 == nil {
			t.Fatalf("change: %v, %s", err, res.Body)
		}
		return *res.JSON200
	}
	set(asha, apiclient.NotificationsChange{Mine: ptr(true)})
	if n := set(mei, apiclient.NotificationsChange{Dangerous: ptr(false), Failed: ptr(true)}); n.Dangerous || !n.Failed || n.Mine || !n.Available || *n.Email != "mei@x" {
		t.Errorf("mei chose %+v", n)
	}
	run(asha, "four", finish("dangerous")) // two reasons, but one email
	dropSafer()
	check("dangerous again", "asha@x: four is dangerous")
	run(asha, "five", finish("safe"))
	dropSafer()
	check("her own", "asha@x: five is safe")
	run(mei, "six", fail)
	check("failed again", "mei@x: six has no result")
	run(mei, "seven", finish("risky"))
	dropSafer()
	check("somebody else's")

	quiet := postOffice(t, pool, nil) // a server without email
	work = quiet
	run(asha, "eight", finish("dangerous"))
	if a, b := rows(t, pool, "rehearsal_news"), rows(t, pool, "emails"); a+b != 0 {
		t.Errorf("without a mailer, %d news and %d emails wait", a, b)
	}
}
