package integration

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/rehearser"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

// testOrg returns the only organization of a test database.
func testOrg(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var id string
	err := pool.QueryRow(t.Context(), "SELECT id FROM organizations").Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		err = pool.QueryRow(t.Context(), "INSERT INTO organizations VALUES (gen_random_uuid(), 'o', now()) RETURNING id").Scan(&id)
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addRehearsal(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	r := rehearsal.Rehearsal{
		OrgID: testOrg(t, pool), ID: uuid.Must(uuid.NewV7()).String(), Status: rehearsal.Queued, CreatedAt: time.Now(),
		Spec: rehearsal.Spec{Name: "n", SchemaSQL: "s", MigrationSQL: "m", Settings: rehearsal.DefaultSettings()},
	}
	if err := postgres.NewRehearsals(pool).Create(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestJobQueue(t *testing.T) {
	pool, _ := newDatabase(t)
	ctx, jobs, store := t.Context(), postgres.NewJobs(pool), postgres.NewRehearsals(pool)
	org := testOrg(t, pool)
	claim := func(worker string, lease time.Duration) *app.Job {
		t.Helper()
		job, err := jobs.Claim(ctx, worker, lease)
		if err != nil {
			t.Fatal(err)
		}
		return job
	}
	status := func(id string) rehearsal.Status {
		t.Helper()
		r, err := store.Get(ctx, org, id)
		if err != nil {
			t.Fatal(err)
		}
		return r.Status
	}

	if job := claim("a", time.Minute); job != nil {
		t.Fatalf("Claim() on an empty queue = %+v", job)
	}
	first, second := addRehearsal(t, pool), addRehearsal(t, pool)
	one := claim("a", time.Minute)
	if one == nil || one.ID != first || one.Attempt != 1 || one.MigrationSQL != "m" || one.StartedAt == nil || status(first) != rehearsal.Running {
		t.Fatalf("Claim() = %+v, want the oldest job", one)
	}

	// The second worker goes silent, so its lease runs out and another one takes over.
	lost := claim("b", 50*time.Millisecond)
	if lost == nil || lost.ID != second {
		t.Fatalf("Claim() = %+v, want the second job", lost)
	}
	if job := claim("c", time.Minute); job != nil {
		t.Fatalf("Claim() = %+v, but both jobs are taken", job)
	}
	time.Sleep(100 * time.Millisecond)
	two := claim("c", time.Minute)
	if two == nil || two.ID != second || two.Attempt != 2 {
		t.Fatalf("Claim() = %+v, want the second attempt at the second job", two)
	}
	for what, err := range map[string]error{
		"Extend":  jobs.Extend(ctx, *lost, time.Minute),
		"Release": jobs.Release(ctx, *lost, 0, 0),
		"Finish":  jobs.Finish(ctx, *lost, rehearsal.Report{Verdict: rehearsal.VerdictSafe}, lost.SaferVersion(rehearsal.Report{Safer: &rehearsal.Safer{SQL: "x"}}, uuid.NewString(), time.Now())),
		"Fail":    jobs.Fail(ctx, *lost, "too late"),
	} {
		if !errors.Is(err, app.ErrJobGone) {
			t.Errorf("%s() by the worker that lost the job = %v", what, err)
		}
	}
	if got := status(second); got != rehearsal.Running {
		t.Errorf("the lost worker changed the status to %s", got)
	}

	if err := errors.Join(jobs.Extend(ctx, *two, time.Minute), jobs.Release(ctx, *two, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := status(second); got != rehearsal.Queued {
		t.Errorf("status after Release = %s", got)
	}
	two = claim("a", time.Minute)
	if err := errors.Join(
		jobs.Finish(ctx, *one, rehearsal.Report{Verdict: rehearsal.VerdictRisky, Tables: []rehearsal.TableReport{{Name: "t", Rows: 3}}}, nil),
		jobs.Fail(ctx, *two, "Bad schema."),
	); err != nil {
		t.Fatal(err)
	}
	report, err := store.Report(ctx, org, first)
	if err != nil || report == nil || report.Tables[0].Rows != 3 {
		t.Errorf("Report() = %+v, %v", report, err)
	}
	done, _ := store.Get(ctx, org, first)
	failed, _ := store.Get(ctx, org, second)
	if done.Status != rehearsal.Finished || done.Verdict != rehearsal.VerdictRisky || done.FinishedAt == nil ||
		failed.Status != rehearsal.Failed || failed.Problem != "Bad schema." {
		t.Errorf("at the end: %+v and %+v", done, failed)
	}
	if job := claim("a", time.Minute); job != nil {
		t.Errorf("Claim() = %+v, but all work is done", job)
	}
}

func TestWorkersNeverShareAJob(t *testing.T) {
	pool, _ := newDatabase(t)
	const count = 20
	for range count {
		addRehearsal(t, pool)
	}
	var mu sync.Mutex
	var workers sync.WaitGroup
	seen := map[string]int{}
	for range 8 {
		workers.Go(func() {
			for {
				job, err := postgres.NewJobs(pool).Claim(t.Context(), "w", time.Minute)
				if err != nil {
					t.Error(err)
				}
				if job == nil {
					return
				}
				mu.Lock()
				seen[job.ID]++
				mu.Unlock()
			}
		})
	}
	workers.Wait()
	if len(seen) != count {
		t.Errorf("claimed %d jobs, want %d", len(seen), count)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("job %s was claimed %d times", id, n)
		}
	}
}

// startWorker runs a worker until the test ends.
func startWorker(t *testing.T, engine *docker.Engine, pool *pgxpool.Pool, id string) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() {
		stopped <- app.Worker{
			Jobs: postgres.NewJobs(pool), Rehearser: rehearser.New(engine, id, 1<<30), Log: slog.New(slog.DiscardHandler), ID: id,
			Poll: 50 * time.Millisecond, Lease: 10 * time.Second, Limit: 5 * time.Minute,
			Now: time.Now, NewID: func() string { return uuid.Must(uuid.NewV7()).String() },
		}.Run(ctx)
	}()
	t.Cleanup(func() {
		stop()
		if err := <-stopped; err != nil {
			t.Error(err)
		}
	})
}

// eventually waits until something is true.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("this never happened: %s", what)
}

func TestCancelStopsTheSandbox(t *testing.T) {
	engine := newEngine(t)
	client, _, pool := newAPI(t)
	// Every sandbox of this test puts its folder here.
	folder, err := os.MkdirTemp("/tmp", "cancel-") // short, because a socket path has a limit
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(folder) })
	t.Setenv("TMPDIR", folder)
	sandboxes := func() int {
		left, err := os.ReadDir(folder)
		if err != nil {
			t.Fatal(err)
		}
		return len(left)
	}
	create := func() uuid.UUID {
		t.Helper()
		res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{
			Name: "n", SchemaSql: ptr("CREATE TABLE a (id int PRIMARY KEY)"), MigrationSql: "SELECT pg_sleep(120)",
		})
		if err != nil || res.JSON201 == nil {
			t.Fatalf("create: %v, %s", err, res.Body)
		}
		return res.JSON201.Id
	}
	cancel := func(id uuid.UUID) {
		t.Helper()
		res, err := client.CancelRehearsalWithResponse(t.Context(), id)
		if err != nil || res.JSON200 == nil || res.JSON200.Status != "cancelled" || res.JSON200.FinishedAt == nil {
			t.Fatalf("cancel: %v, %s", err, res.Body)
		}
	}

	waiting := create()
	cancel(waiting) // before any worker sees it
	running := create()
	startWorker(t, engine, pool, uuid.NewString())
	eventually(t, "the sandbox starts", func() bool { return sandboxes() == 1 })
	cancel(running)
	eventually(t, "the sandbox is gone", func() bool { return sandboxes() == 0 })
	cancel(running) // once more is harmless

	// The worker is free for the next one.
	next := create()
	eventually(t, "the next one runs", func() bool { return sandboxes() == 1 })
	cancel(next)
}

func TestWorkerCleansUpAfterACrash(t *testing.T) {
	engine := newEngine(t)
	pool, _ := newDatabase(t)
	id := uuid.NewString()

	// This is what a worker leaves behind when it is killed: a job that it has for
	// another hour, and a sandbox. There is also a sandbox that is not its own.
	opts := docker.DefaultOptions()
	opts.Owner = id
	crashed := startSandbox(t, opts)
	other := startSandbox(t, docker.DefaultOptions())
	rehearsalID := addRehearsal(t, pool)
	if job, err := postgres.NewJobs(pool).Claim(t.Context(), id, time.Hour); err != nil || job == nil {
		t.Fatal(job, err)
	}

	startWorker(t, engine, pool, id)
	eventually(t, "the job is taken again", func() bool {
		r, err := postgres.NewRehearsals(pool).Get(t.Context(), testOrg(t, pool), rehearsalID)
		return err == nil && r.Status == rehearsal.Failed // its schema is nonsense
	})
	if !gone(socketFolder(t, crashed)) {
		t.Error("the folder of the old sandbox is still there")
	}
	if conn, err := pgx.Connect(t.Context(), crashed.AdminURL); err == nil {
		_ = conn.Close(t.Context())
		t.Error("the old sandbox still answers")
	}
	connect(t, other.AdminURL) // fails the test if this one is gone
}

// From the request to the report, with everything real.
func TestRehearsalFromStartToFinish(t *testing.T) {
	engine := newEngine(t)
	client, _, pool := newAPI(t)
	schema, err := os.ReadFile("../scenarios/shop/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	rows, twoSizes := int64(10_000), true
	create := func(schema, migration string) uuid.UUID {
		t.Helper()
		res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{
			Name: "n", SchemaSql: ptr(schema), MigrationSql: migration, Settings: &apiclient.RehearsalSettings{Rows: &rows, TwoSizes: &twoSizes},
		})
		if err != nil || res.JSON201 == nil {
			t.Fatalf("create: %v, %s", err, res.Body)
		}
		return res.JSON201.Id
	}
	good := create(string(schema), "CREATE INDEX orders_status_idx ON orders (status)")
	sized, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{
		Name: "sized", SchemaSql: ptr(string(schema)), MigrationSql: "CREATE INDEX a ON orders (status)",
		Settings: &apiclient.RehearsalSettings{Rows: &rows, TwoSizes: &twoSizes, Safer: ptr(false), TableSizes: &map[string]int64{"orders": 40_000_000, "customers": 900}},
	})
	if err != nil || sized.JSON201 == nil {
		t.Fatalf("create: %v, %s", err, sized.Body)
	}
	// It holds its lock for longer than the usual limit, but not longer than this one.
	res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{
		Name: "patient", SchemaSql: ptr(string(schema)), MigrationSql: "ALTER TABLE orders ADD COLUMN x int; SELECT pg_sleep(1.2);",
		Settings: &apiclient.RehearsalSettings{Rows: &rows, OneTransaction: ptr(true), RiskyMs: ptr(20_000), DangerousMs: ptr(60_000)},
	})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create: %v, %s", err, res.Body)
	}
	patient := res.JSON201.Id
	bad := create("CREATE TABLE a (spot point NOT NULL)", "DROP TABLE a")

	startWorker(t, engine, pool, uuid.NewString())
	wait := func(id uuid.UUID) *apiclient.Rehearsal {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			res, err := client.GetRehearsalWithResponse(t.Context(), id)
			if err != nil || res.JSON200 == nil {
				t.Fatalf("get: %v, %s", err, res.Body)
			}
			if res.JSON200.FinishedAt != nil {
				return res.JSON200
			}
		}
		t.Fatal("the rehearsal never ended")
		return nil
	}

	if r := wait(good); r.Status != "finished" || r.Verdict == nil || *r.Verdict != "dangerous" || r.Problem != nil {
		t.Errorf("the good one ended as %+v", r)
	}
	answer, err := client.GetReportWithResponse(t.Context(), good)
	if err != nil || answer.JSON200 == nil {
		t.Fatalf("report: %v, %s", err, answer.Body)
	}
	report := answer.JSON200
	if len(report.Tables) != 4 || len(report.Requests) != 8 || len(report.Statements) != 1 || report.Findings[0].Statement != 1 {
		t.Fatalf("report = %s", answer.Body)
	}
	if locks := report.Statements[0].Locks; len(locks) != 1 || locks[0].Mode != "SHARE" || !locks[0].BlocksWrites || locks[0].BlocksReads {
		t.Errorf("locks = %+v", locks)
	}

	if g := report.Growth; g == nil || g.SmallerRows != 2000 || g.Rows != rows || g.MigrationMs <= 0 || g.BlockedMs <= 0 {
		t.Errorf("growth = %+v", g)
	}

	wait(sized.JSON201.Id)
	own, err := client.GetReportWithResponse(t.Context(), sized.JSON201.Id)
	if err != nil || own.JSON200 == nil {
		t.Fatalf("report: %v, %s", err, own.Body)
	}
	if g := own.JSON200.Growth; g == nil || g.Table == nil || *g.Table != "orders" || g.SmallerRows != 2000 || g.Rows != rows || g.RealRows == nil || *g.RealRows != 40_000_000 {
		t.Errorf("growth with real sizes = %+v", g)
	}
	for _, table := range own.JSON200.Tables {
		if want := map[string]int64{"orders": rows, "customers": 900, "products": 100}[table.Name]; want > 0 && table.Rows != want {
			t.Errorf("%s has %d rows, want %d", table.Name, table.Rows, want)
		}
	}

	// The worker went on with a safer version, which is not in the list.
	if report.Safer == nil || !strings.Contains(report.Safer.Sql, "CREATE INDEX CONCURRENTLY orders_status_idx ON orders (status);") {
		t.Fatalf("safer = %+v", report.Safer)
	}
	safer := wait(good).SaferId
	if safer == nil {
		t.Fatal("the original does not know its safer version")
	}
	if r := wait(*safer); r.Verdict == nil || *r.Verdict != "safe" || r.SaferOf == nil || *r.SaferOf != good || r.MigrationSql != report.Safer.Sql {
		t.Errorf("the safer version ended as %+v", r)
	}
	if again, err := client.RehearseSaferWithResponse(t.Context(), good); err != nil || again.JSON200 == nil || again.JSON200.Id != *safer {
		t.Errorf("asking for the safer version again: %s, %v", again.Body, err)
	}
	if list, err := client.ListRehearsalsWithResponse(t.Context(), nil); err != nil || len(list.JSON200.Items) != 4 {
		t.Errorf("the list = %s, %v; want only what the user asked for", list.Body, err)
	}

	if r := wait(patient); r.Verdict == nil || *r.Verdict != "safe" {
		t.Errorf("with generous limits, it ended as %+v", r)
	}
	if r := wait(bad); r.Status != "failed" || r.Problem == nil || *r.Problem !=
		"This schema cannot be rehearsed: table a: column spot has type point, which is not supported yet" {
		t.Errorf("the bad one ended as %+v, %v", r, r.Problem)
	}
	if res, err := client.GetReportWithResponse(t.Context(), bad); err != nil || res.StatusCode() != 404 {
		t.Errorf("a failed rehearsal has a report: %s, %v", res.Body, err)
	}
}
