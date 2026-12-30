// Package runner runs a migration and records the locks that it takes.
package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Options describe what to run, and where.
type Options struct {
	MigratorURL string // runs the migration
	AdminURL    string // watches the locks
	Statements  []Statement
	// OneTransaction runs everything between BEGIN and COMMIT, as many migration
	// tools do. Every lock then lasts until the end.
	OneTransaction bool
	OnStep         func(Statement) // called before each step
}

// Step is what one statement did.
type Step struct {
	Statement
	At     time.Duration // since Result.Start
	Took   time.Duration
	Queued time.Duration // the longest that it waited for a lock itself
	// QueuedFor is the table of that lock. It is empty if Queued is 0, or if it waited
	// for something else, such as the end of another transaction.
	QueuedFor string
	Locks     []Lock
	Waits     []Wait
	// Work on tables that existed before. A step that must run outside a
	// transaction does not report it.
	Work        []Work
	LockTimeout bool // the migration gives up when a lock takes too long
}

// Work is what a step did to the rows of one table.
type Work struct {
	Table   string
	Read    int64 // at least this many; parallel workers do not report theirs
	Changed int64 // updated or deleted
}

// Result is the story of the migration.
type Result struct {
	Start   time.Time
	Took    time.Duration
	Steps   []Step
	Problem string // why the migration failed; empty if it worked
	// SlowQuery is how long somebody else's slow query was running, counted from the
	// start of the migration. It is 0 if there was none.
	SlowQuery time.Duration
}

// GaveUp reports whether the migration stopped because its lock_timeout was over.
func (r Result) GaveUp() bool { return strings.HasSuffix(r.Problem, "(55P03)") }

// Run runs the migration until the end, or until the first statement that fails.
// A migration that fails is a normal result, and not an error.
func Run(ctx context.Context, opts Options) (Result, error) {
	conn, err := pgx.Connect(ctx, opts.MigratorURL)
	if err != nil {
		return Result{}, fmt.Errorf("connect to run the migration: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	admin, err := pgx.Connect(ctx, opts.AdminURL)
	if err != nil {
		return Result{}, fmt.Errorf("connect to watch the migration: %w", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	tables, err := readTables(ctx, admin)
	if err != nil {
		return Result{}, err
	}

	w := &watcher{
		conn: admin, pid: conn.PgConn().PID(), tables: tables,
		locks: map[int64]map[string]*seenLock{}, waits: map[int64]map[waitKey]*Wait{}, queued: map[int64]queue{},
	}
	done, watched := make(chan struct{}), make(chan error, 1)
	go func() { watched <- w.watch(ctx, done) }()

	m := &migration{conn: conn, watcher: w, onStep: opts.OnStep, result: Result{Start: time.Now()}}
	err = m.run(ctx, opts.Statements, opts.OneTransaction)
	m.result.Took = time.Since(m.result.Start)
	close(done)
	if err := errors.Join(err, <-watched); err != nil {
		return Result{}, err
	}
	m.addWhatTheWatcherSaw()
	return m.result, nil
}

type migration struct {
	conn    *pgx.Conn
	watcher *watcher
	onStep  func(Statement)
	result  Result
	held    []heldLock      // locks of the transaction that is open now
	exact   []bool          // for each step, whether Postgres itself told us the locks
	worked  map[uint32]Work // the rows that the open transaction has touched so far
}

type heldLock struct {
	step int
	Lock
}

func (m *migration) run(ctx context.Context, statements []Statement, oneTransaction bool) error {
	if oneTransaction {
		statements = slices.Concat([]Statement{{SQL: "BEGIN"}}, statements, []Statement{{SQL: "COMMIT"}})
	}
	for i, s := range statements {
		if m.onStep != nil {
			m.onStep(s)
		}
		m.watcher.step.Store(int64(i))
		m.result.Steps = append(m.result.Steps, Step{Statement: s})
		m.exact = append(m.exact, false)
		err := m.runStep(ctx, i)
		step := &m.result.Steps[i]
		step.Took = time.Since(m.result.Start) - step.At
		if ctx.Err() != nil {
			return ctx.Err() //nolint:wrapcheck // the caller recognizes it
		}
		if !m.inTransaction() {
			m.release()
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			m.result.Problem = fmt.Sprintf("line %d: %s (%s)", s.Line, pgErr.Message, pgErr.Code)
			break
		}
		if err != nil {
			return fmt.Errorf("run the statement on line %d: %w", s.Line, err)
		}
	}
	if m.inTransaction() {
		if m.result.Problem == "" {
			m.result.Problem = "the migration never commits its transaction, so nothing was saved"
		}
		if err := m.exec(ctx, "ROLLBACK"); err != nil {
			return fmt.Errorf("undo the migration: %w", err)
		}
		m.release()
	}
	return nil
}

// runStep runs one statement. Locks last until the end of a transaction, so we
// put the statement in one, and ask Postgres for the locks just before the end.
// That finds even a lock that lasts a millisecond.
func (m *migration) runStep(ctx context.Context, i int) error {
	step := &m.result.Steps[i]
	step.At = time.Since(m.result.Start)
	if m.inTransaction() || controlsTransaction(step.SQL) {
		if err := m.exec(ctx, step.SQL); err != nil || !m.inTransaction() {
			return err
		}
		return m.inspect(ctx, i)
	}

	if err := m.exec(ctx, "BEGIN"); err != nil {
		return err
	}
	if _, err := m.readWork(ctx); err != nil {
		return err
	}
	err := m.exec(ctx, step.SQL)
	if err == nil {
		if err := m.inspect(ctx, i); err != nil {
			return err
		}
		return m.exec(ctx, "COMMIT")
	}
	if rollback := m.exec(ctx, "ROLLBACK"); rollback != nil {
		return errors.Join(err, rollback)
	}
	if !refusesTransaction(err) {
		return err
	}
	// Some statements, such as CREATE INDEX CONCURRENTLY, must be alone. For those
	// we rely on the watcher.
	step.At = time.Since(m.result.Start)
	return m.exec(ctx, step.SQL)
}

func (m *migration) exec(ctx context.Context, sql string) error {
	_, err := m.conn.PgConn().Exec(ctx, sql).ReadAll()
	return err //nolint:wrapcheck // run turns it into a result
}

func (m *migration) inTransaction() bool { return m.conn.PgConn().TxStatus() != 'I' }

var control = []string{"BEGIN", "START", "COMMIT", "END", "ROLLBACK", "ABORT", "SAVEPOINT", "RELEASE", "PREPARE"}

func controlsTransaction(sql string) bool {
	return slices.Contains(control, strings.ToUpper(wordStart.FindString(sql)))
}

func refusesTransaction(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "25001" || pgErr.Code == "2D000")
}

// inspect asks Postgres what this step did. It must run in the same transaction.
func (m *migration) inspect(ctx context.Context, i int) error {
	step := &m.result.Steps[i]
	work, err := m.readWork(ctx)
	if err != nil {
		return err
	}
	if !controlsTransaction(step.SQL) {
		step.Work = work
	}
	const query = "SELECT pg_catalog.current_setting('lock_timeout') <> '0'"
	if err := m.conn.QueryRow(ctx, query).Scan(&step.LockTimeout); err != nil {
		return fmt.Errorf("read the lock timeout: %w", err)
	}
	return m.readLocks(ctx, i)
}

// readWork returns the rows that were touched since the previous call. The
// counters can start above zero, because Postgres clears them only now and then.
func (m *migration) readWork(ctx context.Context) ([]Work, error) {
	const query = `SELECT relid, seq_tup_read + coalesce(idx_tup_fetch, 0), n_tup_upd + n_tup_del
FROM pg_catalog.pg_stat_xact_all_tables`
	before := m.worked
	m.worked = map[uint32]Work{}
	var out []Work
	rows, _ := m.conn.Query(ctx, query)
	var oid uint32
	var now Work
	_, err := pgx.ForEachRow(rows, []any{&oid, &now.Read, &now.Changed}, func() error {
		m.worked[oid] = now
		diff := Work{m.watcher.tables[oid], now.Read - before[oid].Read, now.Changed - before[oid].Changed}
		if diff.Table != "" && (diff.Read > 0 || diff.Changed > 0) {
			out = append(out, diff)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the work of the step: %w", err)
	}
	slices.SortFunc(out, func(a, b Work) int { return cmp.Compare(a.Table, b.Table) })
	return out, nil
}

// readLocks finds the locks that this step added to the open transaction.
func (m *migration) readLocks(ctx context.Context, i int) error {
	const query = `SELECT relation, mode FROM pg_catalog.pg_locks
WHERE pid = pg_catalog.pg_backend_pid() AND granted AND locktype = 'relation'`
	strongest := map[string]Mode{}
	rows, _ := m.conn.Query(ctx, query)
	var oid uint32
	var name string
	_, err := pgx.ForEachRow(rows, []any{&oid, &name}, func() error {
		if table, ok := m.watcher.tables[oid]; ok {
			strongest[table] = max(strongest[table], parseMode(name))
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("read the locks: %w", err)
	}
	m.exact[i] = true
	for table, mode := range strongest {
		known := slices.ContainsFunc(m.held, func(l heldLock) bool { return l.Table == table && l.Mode >= mode })
		if !known {
			m.held = append(m.held, heldLock{i, Lock{Table: table, Mode: mode}})
		}
	}
	return nil
}

// release ends the locks of a transaction that has just finished.
func (m *migration) release() {
	now := time.Since(m.result.Start)
	for _, l := range m.held {
		step := &m.result.Steps[l.step]
		l.For = now - step.At
		step.Locks = append(step.Locks, l.Lock)
	}
	m.held = nil
}

func (m *migration) addWhatTheWatcherSaw() {
	for i := range m.result.Steps {
		step := &m.result.Steps[i]
		step.Waits = m.watcher.waitsOf(int64(i))
		queued := m.watcher.queued[int64(i)]
		step.Queued, step.QueuedFor = min(queued.longest, step.Took), queued.table
		// A step that gives up and tries again lets others go on in between.
		for l := range step.Locks {
			if seen := m.watcher.locks[int64(i)][step.Locks[l].Table]; seen != nil && seen.gaps {
				step.Locks[l].For = min(step.Locks[l].For, seen.longest)
			}
		}
		if !m.exact[i] {
			for table, seen := range m.watcher.locks[int64(i)] {
				if m.lockedEarlier(i, table, seen.mode) {
					continue
				}
				step.Locks = append(step.Locks, Lock{Table: table, Mode: seen.mode, For: seen.longest})
			}
		}
		slices.SortFunc(step.Locks, func(a, b Lock) int {
			return cmp.Or(cmp.Compare(b.Mode, a.Mode), cmp.Compare(a.Table, b.Table))
		})
	}
}

// lockedEarlier is for a step without exact locks inside a longer transaction,
// such as COMMIT. The watcher still sees the locks of the steps before it.
func (m *migration) lockedEarlier(i int, table string, mode Mode) bool {
	end := m.result.Steps[i].At
	for _, step := range m.result.Steps[:i] {
		for _, l := range step.Locks {
			if l.Table == table && l.Mode >= mode && step.At+l.For > end {
				return true
			}
		}
	}
	return false
}
