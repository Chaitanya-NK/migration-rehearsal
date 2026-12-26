package traffic

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Options describe the traffic.
type Options struct {
	Rate    int           // requests per second, shared equally by all operations
	Timeout time.Duration // a request fails when it has no answer by then
	// Connections are also shared equally. An operation that is stuck can then
	// use up only its own, and does not make the others look stuck.
	Connections int
}

// DefaultOptions suit a sandbox on a laptop.
func DefaultOptions() Options {
	return Options{Rate: 200, Timeout: 30 * time.Second, Connections: 100}
}

// Sample is the story of one request.
type Sample struct {
	Operation
	At         time.Duration // when it was due, counted from the start of the traffic
	Took       time.Duration // from when it was due, so waiting for a connection counts too
	Err        string        // empty if it worked
	Unfinished bool          // we stopped before it had an answer
}

// Run is traffic in progress.
type Run struct {
	opts       Options
	pool       *pgxpool.Pool
	statements []*statement
	start      time.Time

	ctx      context.Context //nolint:containedctx // it ends every request at once
	abort    context.CancelFunc
	stop     chan struct{}
	arrivals sync.WaitGroup
	requests sync.WaitGroup

	mu       sync.Mutex
	samples  []Sample
	reported int // how many samples Status has already described
	waiting  map[*request]struct{}
}

type request struct {
	*statement
	due time.Time
	key []any
}

// Start begins sending requests, and returns at once. End it with Stop.
func Start(ctx context.Context, url string, opts Options) (*Run, error) {
	if opts.Rate < 1 || opts.Timeout <= 0 || opts.Connections < 1 {
		return nil, errors.New("traffic needs a rate, a timeout and at least one connection")
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("read the database address: %w", err)
	}
	config.MaxConns = int32(min(opts.Connections, 1000))
	// Remembered statements would fail once after some migrations. That is a detail
	// of this driver, and not something to blame the migration for.
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	// When a request gives up, tell Postgres. Otherwise it stays in the lock queue.
	config.ConnConfig.BuildContextWatcherHandler = func(conn *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: conn, DeadlineDelay: time.Second}
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("prepare the connections: %w", err)
	}
	statements, err := makeStatements(ctx, pool)
	if err != nil {
		pool.Close()
		return nil, err
	}
	for _, s := range statements {
		s.slots = make(chan struct{}, max(1, opts.Connections/len(statements)))
	}

	r := &Run{
		opts: opts, pool: pool, statements: statements, start: time.Now(),
		stop: make(chan struct{}), waiting: map[*request]struct{}{},
	}
	r.ctx, r.abort = context.WithCancel(ctx)
	r.arrivals.Go(r.send)
	return r, nil
}

// Started returns the moment from which Sample.At counts.
func (r *Run) Started() time.Time { return r.start }

// send starts requests on a fixed schedule, whether or not earlier ones have
// been answered. Real customers do not wait for each other either. If we waited,
// one stuck request would hide all those that should have come after it.
func (r *Run) send() {
	interval := time.Second / time.Duration(r.opts.Rate)
	for n := 0; ; n++ {
		due := r.start.Add(time.Duration(n) * interval)
		select {
		case <-r.stop:
			return
		case <-r.ctx.Done():
			return
		case <-time.After(time.Until(due)):
		}
		s := r.statements[n%len(r.statements)]
		q := &request{statement: s, due: due, key: s.keys[n/len(r.statements)%len(s.keys)]}
		r.mu.Lock()
		r.waiting[q] = struct{}{}
		r.mu.Unlock()
		r.requests.Go(func() { r.finish(q, r.do(q)) })
	}
}

// do sends one request. It returns the text of the error, or nothing if it worked.
func (r *Run) do(q *request) string {
	ctx, cancel := context.WithDeadlineCause(r.ctx, q.due.Add(r.opts.Timeout), fmt.Errorf("no answer within %s", r.opts.Timeout))
	defer cancel()
	select {
	case q.slots <- struct{}{}:
		defer func() { <-q.slots }()
	case <-ctx.Done():
		return context.Cause(ctx).Error()
	}
	_, err := r.pool.Exec(ctx, q.sql, q.key...)
	switch {
	case err == nil:
		return ""
	case ctx.Err() != nil:
		return context.Cause(ctx).Error()
	default:
		return err.Error()
	}
}

func (r *Run) finish(q *request, problem string) {
	s := Sample{Operation: q.Operation, At: q.due.Sub(r.start), Took: time.Since(q.due), Err: problem}
	if problem != "" && r.ctx.Err() != nil {
		s.Err, s.Unfinished = "", true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.waiting, q)
	r.samples = append(r.samples, s)
}

// Stop sends no more requests, gives those in progress some time to finish, and
// returns every sample in the order in which the requests were due. Call it once.
func (r *Run) Stop(grace time.Duration) []Sample {
	close(r.stop)
	r.arrivals.Wait()
	timer := time.AfterFunc(grace, r.abort)
	r.requests.Wait()
	timer.Stop()
	r.abort()
	r.pool.Close()
	slices.SortStableFunc(r.samples, func(a, b Sample) int { return int(a.At - b.At) })
	return r.samples
}

// Status describes what happened since the previous call, and what is stuck now.
type Status struct {
	Finished int
	Failed   int
	Slowest  time.Duration
	Stuck    []Stuck
}

// Stuck is an operation with requests that have waited longer than 100 ms.
type Stuck struct {
	Operation
	Requests int
	Longest  time.Duration
}

// Status reports on the traffic while it runs.
func (r *Run) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out Status
	for _, s := range r.samples[r.reported:] {
		out.Finished++
		if s.Err != "" {
			out.Failed++
		}
		out.Slowest = max(out.Slowest, s.Took)
	}
	r.reported = len(r.samples)

	now := time.Now()
	for _, s := range r.statements {
		stuck := Stuck{Operation: s.Operation}
		for q := range r.waiting {
			if age := now.Sub(q.due); q.statement == s && age > 100*time.Millisecond {
				stuck.Requests++
				stuck.Longest = max(stuck.Longest, age)
			}
		}
		if stuck.Requests > 0 {
			out.Stuck = append(out.Stuck, stuck)
		}
	}
	return out
}
