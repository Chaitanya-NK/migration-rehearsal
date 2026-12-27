package integration

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/github"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

// fakeGitHub has one repository, asha/storefront, with these pull requests.
type fakeGitHub struct {
	mu      sync.Mutex
	key     *rsa.PublicKey
	pulls   []fakePull
	checks  []fakeCheck
	reads   int // files that somebody has read
	blocked bool
	broken  bool // no new checks
}

type fakePull struct {
	number int
	sha    string
	repo   int64
	files  map[string]string // the new ones
}

type fakeCheck struct {
	sha         string
	updates     int
	annotations int
	Name        string
	Status      string
	Conclusion  string
	Output      struct {
		Title, Summary, Text string
		Annotations          []struct {
			Path      string
			StartLine int `json:"start_line"`
		}
	}
}

func (f *fakeGitHub) signedByUs(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	signature, _ := base64.RawURLEncoding.DecodeString(parts[2])
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var c struct {
		Iss      string
		Iat, Exp int64
	}
	_ = json.Unmarshal(claims, &c)
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return rsa.VerifyPKCS1v15(f.key, crypto.SHA256, sum[:], signature) == nil && c.Iss == "client" && c.Exp-time.Now().Unix() <= 600 && c.Iat < time.Now().Unix()
}

func (f *fakeGitHub) handler() http.Handler {
	mux := http.NewServeMux()
	type object = map[string]any
	handle := func(pattern string, answer func(r *http.Request) any) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			defer f.mu.Unlock()
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			asApp := strings.HasPrefix(r.URL.Path, "/app")
			if asApp && !f.signedByUs(token) || !asApp && (token != "installation-7" || f.blocked) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			switch body := answer(r).(type) {
			case nil:
				w.WriteHeader(http.StatusNotFound)
			case int:
				w.WriteHeader(body)
			case string:
				_, _ = w.Write([]byte(body))
			default:
				_ = json.NewEncoder(w).Encode(body)
			}
		})
	}
	handle("GET /app", func(*http.Request) any { return object{"html_url": "https://github.com/apps/x"} })
	handle("GET /app/installations", func(*http.Request) any {
		return []object{{"id": 7}, {"id": 8, "suspended_at": time.Now()}}
	})
	handle("POST /app/installations/7/access_tokens", func(*http.Request) any {
		return object{"token": "installation-7", "expires_at": time.Now().Add(time.Hour)}
	})
	handle("GET /installation/repositories", func(*http.Request) any {
		return object{"repositories": []object{{"id": 70, "full_name": "asha/storefront", "private": true}, {"id": 71, "full_name": "asha/old", "archived": true}}}
	})
	handle("GET /repos/asha/storefront/collaborators/{login}/permission", func(r *http.Request) any {
		switch r.PathValue("login") {
		case "asha", "former": // somebody new has taken the login "former"
			return object{"permission": "admin", "user": object{"id": 1}}
		case "reader":
			return object{"permission": "read", "user": object{"id": 3}}
		}
		return nil
	})
	const repo = "/repos/asha/storefront"
	handle("GET "+repo+"/pulls", func(*http.Request) any {
		out := []object{}
		for _, p := range f.pulls {
			out = append(out, object{"number": p.number, "title": fmt.Sprintf("Change %d", p.number), "head": object{"sha": p.sha, "repo": object{"id": p.repo}}})
		}
		return out
	})
	handle("GET "+repo+"/pulls/{number}/files", func(r *http.Request) any {
		for _, p := range f.pulls {
			if fmt.Sprint(p.number) == r.PathValue("number") {
				out := []object{{"filename": "db/migrations/old.sql", "status": "modified"}, {"filename": "main.go", "status": "added"}}
				for path := range p.files {
					out = append(out, object{"filename": path, "status": "added"})
				}
				return out
			}
		}
		return nil
	})
	handle("GET "+repo+"/contents/{path...}", func(r *http.Request) any {
		f.reads++
		for _, p := range f.pulls {
			if sql, ok := p.files[r.PathValue("path")]; ok && p.sha == r.URL.Query().Get("ref") && strings.Contains(r.Header.Get("Accept"), "raw") {
				return sql
			}
		}
		return nil
	})
	save := func(r *http.Request, c *fakeCheck) any {
		c.Output.Annotations = nil
		if err := json.NewDecoder(r.Body).Decode(c); err != nil || c.Output.Title == "" || c.Output.Summary == "" ||
			(c.Status == "completed") != (c.Conclusion != "") || len(c.Output.Annotations) > 50 || len(c.Output.Text) > 65535 {
			return http.StatusUnprocessableEntity
		}
		c.updates++
		c.annotations += len(c.Output.Annotations)
		return nil
	}
	handle("POST "+repo+"/check-runs", func(r *http.Request) any {
		if f.broken {
			return http.StatusBadGateway
		}
		all, err := io.ReadAll(r.Body)
		var head struct {
			SHA string `json:"head_sha"`
		}
		if err != nil || json.Unmarshal(all, &head) != nil || head.SHA == "" {
			return http.StatusUnprocessableEntity
		}
		r.Body = io.NopCloser(bytes.NewReader(all))
		c := fakeCheck{sha: head.SHA}
		if bad := save(r, &c); bad != nil {
			return bad
		}
		f.checks = append(f.checks, c)
		return object{"id": len(f.checks)}
	})
	handle("PATCH "+repo+"/check-runs/{id}", func(r *http.Request) any {
		var id int
		_, _ = fmt.Sscan(r.PathValue("id"), &id)
		if id < 1 || id > len(f.checks) {
			return nil
		}
		if bad := save(r, &f.checks[id-1]); bad != nil {
			return bad
		}
		return object{"id": id}
	})
	return mux
}

func (f *fakeGitHub) set(pulls ...fakePull) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pulls = pulls
}

// last returns the latest check of a commit.
func (f *fakeGitHub) last(t *testing.T, sha string) fakeCheck {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.checks) - 1; i >= 0; i-- {
		if f.checks[i].sha == sha {
			return f.checks[i]
		}
	}
	t.Fatalf("there is no check for %s", sha)
	return fakeCheck{}
}

func newGitHub(t *testing.T) (*fakeGitHub, *github.App) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeGitHub{key: &key.PublicKey}
	srv := httptest.NewServer(fake.handler())
	t.Cleanup(srv.Close)
	file := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	host, err := github.NewApp("client", base64.StdEncoding.EncodeToString(file))
	if err != nil {
		t.Fatal(err)
	}
	host.APIURL = srv.URL
	return fake, host
}

// pullRequests also returns a function that does everything there is to do now.
func pullRequests(t *testing.T, pool *pgxpool.Pool, host app.CodeHost) func() {
	t.Helper()
	clock := time.Now()
	s := app.PullRequests{
		Host: host, Store: postgres.NewPullRequests(pool), Projects: postgres.NewProjects(pool), Rehearsals: postgres.NewRehearsals(pool),
		CheckSQL: func(sql string) error { _, err := runner.Split(sql); return err },
		Now:      func() time.Time { return clock }, NewID: func() string { return uuid.Must(uuid.NewV7()).String() },
		Log: slog.New(slog.DiscardHandler), Site: "http://localhost:5173", Every: 30 * time.Second,
	}
	return func() {
		t.Helper()
		clock = clock.Add(time.Minute)
		for _, step := range []func(context.Context) (bool, error){s.Look, s.Report} {
			for more, n := true, 0; more; n++ {
				var err error
				if more, err = step(t.Context()); err != nil || n > 20 {
					t.Fatalf("after %d steps: %v", n, err)
				}
			}
		}
	}
}

func connectRepository(t *testing.T, client *apiclient.ClientWithResponses, p apiclient.Project, folder string) apiclient.Project {
	t.Helper()
	res, err := client.ConnectRepositoryWithResponse(t.Context(), p.Id, apiclient.NewConnection{RepositoryId: 70, Folder: &folder})
	if err != nil || res.JSON200 == nil || res.JSON200.Repository == nil {
		t.Fatalf("connect: %v, %s", err, res.Body)
	}
	return *res.JSON200
}

func TestPullRequestGetsItsVerdict(t *testing.T) {
	fake, host := newGitHub(t)
	client, _, pool := newAPIWith(t, host)
	ctx := t.Context()
	p := newProject(t, client, "storefront")
	if got := connectRepository(t, client, p, "/db/migrations/").Repository; got.Folder != "db/migrations" || got.Name != "asha/storefront" || !got.FailDangerous || got.LookedAt != nil {
		t.Errorf("repository = %+v", got)
	}
	step := pullRequests(t, pool, host)
	jobs := postgres.NewJobs(pool)
	claim := func() app.Job {
		t.Helper()
		job, err := jobs.Claim(ctx, "w", time.Minute)
		if err != nil || job == nil {
			t.Fatal(job, err)
		}
		return *job
	}

	two := map[string]string{
		"db/migrations/2.sql":        "-- +goose NO TRANSACTION\nALTER TABLE a ADD y int;\n-- +goose Down\nDROP TABLE a;",
		"db/migrations/1.sql":        "\nALTER TABLE a ADD x int",
		"db/migrations/1.down.sql":   "DROP TABLE a",
		"elsewhere/migrations/9.sql": "DROP TABLE a",
	}
	fake.set(
		fakePull{1, "aaa", 70, two},
		fakePull{2, "bbb", 70, nil},
		fakePull{3, "ccc", 99, two}, // a fork
		fakePull{4, "ddd", 70, map[string]string{"db/migrations/4.sql": "SELECT 'never ends"}},
	)
	step()
	if c := fake.last(t, "aaa"); c.Name != "Migration rehearsal (storefront)" || c.Status != "queued" {
		t.Errorf("at first: %+v", c)
	}
	if c := fake.last(t, "bbb"); c.Conclusion != "skipped" {
		t.Errorf("without migrations: %+v", c)
	}
	if c := fake.last(t, "ddd"); c.Conclusion != "failure" || !strings.Contains(c.Output.Summary, "never ends") {
		t.Errorf("a broken migration: %+v", c)
	}
	if len(fake.checks) != 3 {
		t.Errorf("%d checks, want none for the fork", len(fake.checks))
	}

	job := claim()
	if strings.Contains(job.MigrationSQL, "DROP") || strings.Index(job.MigrationSQL, "ADD x") > strings.Index(job.MigrationSQL, "ADD y") ||
		job.SchemaSQL != oneTable || job.Settings.OneTransaction || job.Settings.Rows != 5000 || job.Name != "1 and 1 more" {
		t.Errorf("job = %+v", job.Spec)
	}
	statements, err := runner.Split(job.MigrationSQL)
	if err != nil || len(statements) != 2 {
		t.Fatal(statements, err)
	}
	reads := fake.reads
	step()
	if c := fake.last(t, "aaa"); c.Status != "in_progress" {
		t.Errorf("while it runs: %+v", c)
	}
	if fake.reads != reads {
		t.Error("it read the files of an old commit again")
	}

	report := rehearsal.Report{
		Verdict: "dangerous", Findings: []rehearsal.Finding{{Level: "dangerous", Statement: 2, Text: "It stops everything."}},
		Statements: []rehearsal.StatementReport{{Line: statements[0].Line}, {Line: statements[1].Line}},
		Requests:   []rehearsal.RequestReport{}, Tables: []rehearsal.TableReport{}, Safer: &rehearsal.Safer{SQL: "SELECT 'better';"},
	}
	if err := jobs.Finish(ctx, job, report, job.SaferVersion(report, uuid.Must(uuid.NewV7()).String(), time.Now())); err != nil {
		t.Fatal(err)
	}
	step()
	c := fake.last(t, "aaa")
	if c.Conclusion != "failure" || len(c.Output.Annotations) != 1 || c.Output.Annotations[0].Path != "db/migrations/2.sql" || c.Output.Annotations[0].StartLine != 2 ||
		!strings.Contains(c.Output.Summary, "rehearse it now") || !strings.Contains(c.Output.Text, "better") {
		t.Errorf("when it is over: %+v", c)
	}
	safe := rehearsal.Report{Verdict: "safe"}
	if err := jobs.Finish(ctx, claim(), safe, nil); err != nil {
		t.Fatal(err)
	}
	step()
	step() // nothing is new now
	if c := fake.last(t, "aaa"); c.annotations != 1 || !strings.Contains(c.Output.Summary, "**Safe**") || c.updates != 4 {
		t.Errorf("after the safer version: %+v", c)
	}

	list, err := client.ListRehearsalsWithResponse(ctx, nil)
	if err != nil || len(list.JSON200.Items) != 1 {
		t.Fatalf("list: %s, %v", list.Body, err)
	}
	if pr := list.JSON200.Items[0].PullRequest; pr == nil || pr.Number != 1 || pr.Title != "Change 1" || pr.Url != "https://github.com/asha/storefront/pull/1" {
		t.Errorf("pull request = %+v", pr)
	}
	one, err := client.GetRehearsalWithResponse(ctx, list.JSON200.Items[0].Id)
	if err != nil || one.JSON200.PullRequest == nil {
		t.Errorf("rehearsal = %s, %v", one.Body, err)
	}
	if safer, err := client.GetRehearsalWithResponse(ctx, *one.JSON200.SaferId); err != nil || safer.JSON200.PullRequest == nil {
		t.Errorf("the safer version = %s, %v", safer.Body, err)
	}
	if now, err := client.GetProjectWithResponse(ctx, p.Id); err != nil || now.JSON200.Repository.LookedAt == nil || now.JSON200.Repository.Problem != nil {
		t.Errorf("project = %s, %v", now.Body, err)
	}
}

func TestNewCommitReplacesTheOldOne(t *testing.T) {
	fake, host := newGitHub(t)
	client, _, pool := newAPIWith(t, host)
	p := newProject(t, client, "storefront")
	connectRepository(t, client, p, "db")
	step := pullRequests(t, pool, host)
	count := func() int {
		list, err := client.ListRehearsalsWithResponse(t.Context(), nil)
		if err != nil || list.JSON200 == nil {
			t.Fatal(err)
		}
		return len(list.JSON200.Items)
	}
	files := map[string]string{"db/1.sql": "SELECT 1"}
	fake.set(fakePull{1, "aaa", 70, files})
	step()
	fake.set(fakePull{1, "bbb", 70, files})
	step()
	if n := count(); n != 1 || fake.last(t, "bbb").Status != "queued" || fake.last(t, "aaa").Status != "queued" {
		t.Errorf("the same migration was rehearsed %d times", n)
	}
	fake.set(fakePull{1, "ccc", 70, map[string]string{"db/1.sql": "SELECT 2"}})
	step()
	if n := count(); n != 2 || fake.last(t, "aaa").Conclusion != "cancelled" || fake.last(t, "bbb").Conclusion != "cancelled" || fake.last(t, "ccc").Status != "queued" {
		t.Errorf("after a change: %d rehearsals, %+v", n, fake.checks)
	}
	// Going back to an earlier commit starts again, because that one was cancelled.
	fake.set(fakePull{1, "aaa", 70, files})
	step()
	step()
	if n := count(); n != 3 || fake.last(t, "aaa").Status != "queued" || len(fake.checks) != 4 {
		t.Errorf("after going back: %d rehearsals, %+v", n, fake.checks)
	}
	// A newer schema can change the answer, even for the same files.
	if res, err := client.UploadSchemaWithResponse(t.Context(), p.Id, apiclient.SchemaUpload{Sql: "CREATE TABLE b ()"}); err != nil || res.JSON200 == nil {
		t.Fatal(err)
	}
	fake.set(fakePull{1, "eee", 70, files})
	step()
	if n := count(); n != 4 {
		t.Errorf("with a new schema: %d rehearsals, want 4", n)
	}
}

func TestGitHubCanBeAway(t *testing.T) {
	fake, host := newGitHub(t)
	client, _, pool := newAPIWith(t, host)
	p := newProject(t, client, "storefront")
	connectRepository(t, client, p, "")
	step := pullRequests(t, pool, host)
	repository := func() *apiclient.Connection {
		got, err := client.GetProjectWithResponse(t.Context(), p.Id)
		if err != nil || got.JSON200 == nil {
			t.Fatal(err)
		}
		return got.JSON200.Repository
	}
	fake.blocked = true
	step()
	if r := repository(); r.Problem == nil || !strings.Contains(*r.Problem, "does not let the app") {
		t.Errorf("repository = %+v", r)
	}
	fake.blocked, fake.broken = false, true
	fake.set(fakePull{1, "aaa", 70, map[string]string{"1.sql": "SELECT 1"}})
	step()
	if r := repository(); r.Problem != nil || len(fake.checks) != 0 {
		t.Errorf("repository = %+v, checks %+v", r, fake.checks)
	}
	fake.broken = false
	if res, err := client.DeleteProjectWithResponse(t.Context(), p.Id); err != nil || res.StatusCode() != http.StatusNoContent {
		t.Fatal(err)
	}
	step() // the check still gets its result
	if c := fake.last(t, "aaa"); c.Status != "queued" {
		t.Errorf("later: %+v", c)
	}
}

func TestWhoCanConnect(t *testing.T) {
	_, host := newGitHub(t)
	local, address, pool := newAPIWith(t, host)
	theirs := newProject(t, local, "storefront")
	for _, c := range []struct {
		who  account.Profile
		sees int
	}{
		{account.Profile{GitHubID: 1, Login: "asha"}, 1},
		{account.Profile{GitHubID: 2, Login: "former"}, 0},
		{account.Profile{GitHubID: 3, Login: "reader"}, 0},
		{account.Profile{GitHubID: 4, Login: "stranger"}, 0},
	} {
		token, _, err := newAccounts(pool).SignIn(t.Context(), c.who, "")
		if err != nil {
			t.Fatal(err)
		}
		client := clientWithToken(t, address, token)
		list, err := client.ListRepositoriesWithResponse(t.Context())
		if err != nil || list.JSON200 == nil || !list.JSON200.Available || len(list.JSON200.Repositories) != c.sees || *list.JSON200.InstallUrl != "https://github.com/apps/x/installations/new" {
			t.Errorf("%s sees %s, %v", c.who.Login, list.Body, err)
		}
		mine := newProject(t, client, "mine")
		res, err := client.ConnectRepositoryWithResponse(t.Context(), mine.Id, apiclient.NewConnection{RepositoryId: 70})
		if err != nil || (res.JSON200 != nil) != (c.sees > 0) {
			t.Errorf("%s connects: %s, %v", c.who.Login, res.Body, err)
		}
		other, err := client.ConnectRepositoryWithResponse(t.Context(), theirs.Id, apiclient.NewConnection{RepositoryId: 70})
		if err != nil || other.StatusCode() != http.StatusNotFound {
			t.Errorf("%s changes the project of others: %s, %v", c.who.Login, other.Body, err)
		}
	}
	connectRepository(t, local, theirs, "db")
	for range 2 {
		if res, err := local.DisconnectRepositoryWithResponse(t.Context(), theirs.Id); err != nil || res.JSON200 == nil || res.JSON200.Repository != nil {
			t.Errorf("disconnect: %s, %v", res.Body, err)
		}
	}

	without, _, _ := newAPI(t) // a server without a key
	list, err := without.ListRepositoriesWithResponse(t.Context())
	if err != nil || list.JSON200 == nil || list.JSON200.Available {
		t.Errorf("without a key: %s, %v", list.Body, err)
	}
	if _, err := github.NewApp("client", "~/key.pem"); err == nil || !strings.Contains(err.Error(), "content of the .pem file") {
		t.Errorf("a file name as the key: %v", err)
	}
}
