package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi"
)

// site is an address, with a browser that is signed in there.
type site struct {
	URL     string
	Browser *http.Client
}

func newBrowser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Jar: jar}
}

// newAPI serves the real API, on a real database.
func newAPI(t *testing.T) (*apiclient.ClientWithResponses, site, *pgxpool.Pool) {
	t.Helper()
	return newAPIWith(t, nil)
}

// newAPIWith also takes GitHub, which may be nil.
func newAPIWith(t *testing.T, host app.CodeHost) (*apiclient.ClientWithResponses, site, *pgxpool.Pool) {
	t.Helper()
	pool, _ := newDatabase(t)
	newID := func() string { return uuid.Must(uuid.NewV7()).String() }
	projects := postgres.NewProjects(pool)
	audit := app.Audit{Store: postgres.NewAudit(pool), Now: time.Now, NewID: newID, Log: slog.New(slog.DiscardHandler)}
	projectService := app.Projects{Store: projects, Now: time.Now, NewID: newID, CountTables: seed.CountTables, Audit: audit}
	srv := httptest.NewUnstartedServer(httpapi.New(httpapi.Deps{
		Log: slog.New(slog.DiscardHandler), Database: pool,
		Auth: httpapi.Auth{
			Local: true, Tokens: app.Tokens{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Audit: audit},
			Accounts: app.Accounts{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Audit: audit},
		},
		Rehearsals: app.Rehearsals{
			Store: postgres.NewRehearsals(pool), Projects: projects, Now: time.Now,
			NewID:    newID,
			Audit:    audit,
			CheckSQL: func(sql string) error { _, err := runner.Split(sql); return err },
			FindHints: func(sql string, one bool) []rehearsal.Hint {
				return []rehearsal.Hint{{Note: rehearsal.Note{Line: 1, Text: fmt.Sprint(sql, one)}}}
			},
		},
		Projects:     projectService,
		Teams:        app.Teams{Store: postgres.NewAccounts(pool), Now: time.Now, NewID: newID, Site: "https://r.example/", Audit: audit, Mail: true},
		Audit:        audit,
		Repositories: app.Repositories{Host: host, Store: postgres.NewPullRequests(pool), Projects: projectService},
	}))
	srv.Config.ReadTimeout = 3 * time.Second // a live stream must survive this
	srv.Start()
	t.Cleanup(srv.Close)
	browser := newBrowser(t)
	client, err := apiclient.NewClientWithResponses(srv.URL, apiclient.WithHTTPClient(browser))
	if err != nil {
		t.Fatal(err)
	}
	if res, err := client.SignInLocallyWithResponse(t.Context()); err != nil || res.StatusCode() != http.StatusNoContent {
		t.Fatalf("sign in: %v, %s", err, res.Body)
	}
	return client, site{srv.URL, browser}, pool
}

func TestCreateAndReadRehearsals(t *testing.T) {
	client, _, _ := newAPI(t)
	ctx := t.Context()
	rows := int64(5000)
	body := apiclient.NewRehearsal{
		Name: "Add an index", SchemaSql: ptr("CREATE TABLE a (n int); -- é"), MigrationSql: "CREATE INDEX ON a (n)",
		Settings: &apiclient.RehearsalSettings{Rows: &rows},
	}
	var ids []uuid.UUID
	for range 3 {
		res, err := client.CreateRehearsalWithResponse(ctx, body)
		if err != nil {
			t.Fatal(err)
		}
		if res.JSON201 == nil {
			t.Fatalf("create answered %s: %s", res.Status(), res.Body)
		}
		ids = append(ids, res.JSON201.Id)
	}

	res, err := client.GetRehearsalWithResponse(ctx, ids[0])
	if err != nil || res.JSON200 == nil {
		t.Fatalf("get answered %s, %v", res.Status(), err)
	}
	got := res.JSON200
	if got.Name != body.Name || got.SchemaSql != *body.SchemaSql || got.MigrationSql != body.MigrationSql || got.Status != "queued" {
		t.Errorf("got %+v, want what we sent", got)
	}
	// We chose the rows. The rest are defaults.
	if s := got.Settings; *s.Rows != rows || *s.PostgresVersion != 17 || *s.TrafficRate != 200 || *s.OneTransaction {
		t.Errorf("settings: %d rows, PostgreSQL %d, traffic %d, one transaction %t", *s.Rows, *s.PostgresVersion, *s.TrafficRate, *s.OneTransaction)
	}

	limit := 2
	first, err := client.ListRehearsalsWithResponse(ctx, &apiclient.ListRehearsalsParams{Limit: &limit})
	if err != nil || first.JSON200 == nil {
		t.Fatalf("list answered %s, %v", first.Status(), err)
	}
	if page := first.JSON200; len(page.Items) != 2 || page.Items[0].Id != ids[2] || page.Next == nil {
		t.Fatalf("first page = %+v, want the two newest and a next page", page)
	}
	second, err := client.ListRehearsalsWithResponse(ctx, &apiclient.ListRehearsalsParams{Before: first.JSON200.Next})
	if err != nil || second.JSON200 == nil {
		t.Fatalf("list answered %s, %v", second.Status(), err)
	}
	if page := second.JSON200; len(page.Items) != 1 || page.Items[0].Id != ids[0] || page.Next != nil {
		t.Errorf("second page = %+v, want the oldest and no next page", page)
	}
}

func TestAPIGivesHints(t *testing.T) {
	client, _, _ := newAPI(t)
	one := true
	res, err := client.GetHintsWithResponse(t.Context(), apiclient.GetHintsJSONRequestBody{MigrationSql: "x", OneTransaction: &one})
	if err != nil || res.JSON200 == nil || len(res.JSON200.Hints) != 1 || res.JSON200.Hints[0].Text != "xtrue" {
		t.Errorf("hints = %s, %v", res.Body, err)
	}
	long := strings.Repeat("a", 1<<20+1)
	if res, err := client.GetHintsWithResponse(t.Context(), apiclient.GetHintsJSONRequestBody{MigrationSql: long}); err != nil || res.JSON200 == nil || len(res.JSON200.Hints) != 0 {
		t.Errorf("a long migration: %s, %v", res.Body, err)
	}
}

func TestAPIExplainsBadRequests(t *testing.T) {
	_, address, _ := newAPI(t)
	const good = `{"name":"n","schemaSql":"CREATE TABLE a ()","migrationSql":"DROP TABLE a"}`
	cases := map[string]struct {
		method, path, body string
		site               string // what a browser says about where the request comes from
		status             int
		code, detail       string
	}{
		"good":           {"POST", "", good, "same-origin", 201, "", ""},
		"other website":  {"POST", "", good, "cross-site", 403, "other_website", "not allowed"},
		"not JSON":       {"POST", "", "hello", "", 400, "invalid_request", ""},
		"empty":          {"POST", "", "{}", "", 400, "invalid_rehearsal", "The schema is empty."},
		"broken SQL":     {"POST", "", `{"name":"n","schemaSql":"x","migrationSql":"SELECT 'oh"}`, "", 400, "invalid_migration", "line 1: this string never ends"},
		"zero byte":      {"POST", "", `{"name":"n","schemaSql":"x\u0000","migrationSql":"SELECT 1"}`, "", 400, "invalid_rehearsal", "zero byte"},
		"much too large": {"POST", "", `{"name":"` + strings.Repeat("a", 33<<20) + `"}`, "", 400, "request_too_large", "at most 32 MB"},
		"not an ID":      {"GET", "/42", "", "", 400, "invalid_request", ""},
		"unknown ID":     {"GET", "/019b5a00-0000-7000-8000-000000000000", "", "", 404, "rehearsal_not_found", "no such rehearsal"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), c.method, address.URL+"/api/v1/rehearsals"+c.path, bytes.NewBufferString(c.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			if c.site != "" {
				req.Header.Set("Sec-Fetch-Site", c.site)
			}
			res, err := address.Browser.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = res.Body.Close() }()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if c.status == http.StatusCreated && res.StatusCode == c.status {
				return
			}
			var problem apiclient.Problem
			if err := json.Unmarshal(body, &problem); err != nil {
				t.Fatalf("%v: %s", err, body)
			}
			if res.StatusCode != c.status || problem.Code != c.code {
				t.Fatalf("got %d %s, want %d %s", res.StatusCode, body, c.status, c.code)
			}
			if c.detail != "" && (problem.Detail == nil || !strings.Contains(*problem.Detail, c.detail)) {
				t.Errorf("got %s, want %q", body, c.detail)
			}
		})
	}
}

func TestFilterAndStats(t *testing.T) {
	client, _, pool := newAPI(t)
	jobs := postgres.NewJobs(pool)
	for name, report := range map[string]rehearsal.Report{
		"add_orders_index": {Verdict: rehearsal.VerdictDangerous, Requests: []rehearsal.RequestReport{{SlowestMs: 8400}, {SlowestMs: 3}}},
		"100% safe":        {Verdict: rehearsal.VerdictSafe, Requests: []rehearsal.RequestReport{{SlowestMs: 14}}},
	} {
		if _, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{Name: name, SchemaSql: ptr("s"), MigrationSql: "m"}); err != nil {
			t.Fatal(err)
		}
		job, err := jobs.Claim(t.Context(), "w", time.Minute)
		if err != nil || job == nil {
			t.Fatal(job, err)
		}
		if err := jobs.Finish(t.Context(), *job, report, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{Name: "still waiting", SchemaSql: ptr("s"), MigrationSql: "m"}); err != nil {
		t.Fatal(err)
	}

	dangerous := apiclient.VerdictDangerous
	for want, params := range map[string]apiclient.ListRehearsalsParams{
		"add_orders_index": {Verdict: &dangerous},
		"100% safe":        {Search: ptr("% SAFE")}, // no wildcard, and the case does not matter
		"":                 {Verdict: &dangerous, Search: ptr("safe")},
	} {
		res, err := client.ListRehearsalsWithResponse(t.Context(), &params)
		if err != nil || res.JSON200 == nil {
			t.Fatalf("list: %v, %s", err, res.Body)
		}
		got := ""
		for _, r := range res.JSON200.Items {
			got += r.Name
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}

	res, err := client.GetRehearsalStatsWithResponse(t.Context())
	if err != nil || res.JSON200 == nil {
		t.Fatalf("stats: %v, %s", err, res.Body)
	}
	s := res.JSON200
	if s.Total != 3 || s.Dangerous != 1 || s.LongestWaitMs != 8400 || s.LongestWaitName != "add_orders_index" ||
		len(s.PerDay) != 30 || s.PerDay[29] != 3 || s.PerDay[28] != 0 {
		t.Errorf("stats = %+v", s)
	}
}

func ptr[T any](value T) *T { return &value }
