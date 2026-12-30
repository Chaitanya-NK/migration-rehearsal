package runner

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

// Mode is the strength of a table lock, from 1 (weakest) to 8 (strongest).
type Mode int

// The names that the PostgreSQL manual uses, and those in pg_locks.
var modes = []struct{ name, internal string }{
	{"UNKNOWN", ""},
	{"ACCESS SHARE", "AccessShareLock"},
	{"ROW SHARE", "RowShareLock"},
	{"ROW EXCLUSIVE", "RowExclusiveLock"},
	{"SHARE UPDATE EXCLUSIVE", "ShareUpdateExclusiveLock"},
	{"SHARE", "ShareLock"},
	{"SHARE ROW EXCLUSIVE", "ShareRowExclusiveLock"},
	{"EXCLUSIVE", "ExclusiveLock"},
	{"ACCESS EXCLUSIVE", "AccessExclusiveLock"},
}

func parseMode(internal string) Mode {
	for i, m := range modes {
		if m.internal == internal {
			return Mode(i)
		}
	}
	return 0
}

func (m Mode) String() string { return modes[m].name }

// BlocksReads reports whether SELECT must wait.
func (m Mode) BlocksReads() bool { return m == 8 }

// BlocksWrites reports whether INSERT, UPDATE and DELETE must wait.
func (m Mode) BlocksWrites() bool { return m >= 5 }

// Lock is the strongest lock that a step took on one table.
type Lock struct {
	Table string
	Mode  Mode
	// For is the time that the step queued for the lock and then held it. Others
	// have to wait in both cases.
	For time.Duration
}

// Wait is a group of requests that had to wait for the migration.
type Wait struct {
	Table    string
	Mode     Mode // what the requests asked for; 0 if they wait for a row, not for the table
	Requests int  // the most at any one moment
	Longest  time.Duration
}

// tablesQuery lists the tables that exist before the migration. Nobody can wait
// for a table that is new, so we ignore those.
const tablesQuery = `
SELECT c.oid, CASE n.nspname WHEN 'public' THEN '' ELSE n.nspname || '.' END || c.relname
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p', 'm') AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`

func readTables(ctx context.Context, conn *pgx.Conn) (map[uint32]string, error) {
	out := map[uint32]string{}
	rows, _ := conn.Query(ctx, tablesQuery) // the error comes back from ForEachRow
	var oid uint32
	var name string
	_, err := pgx.ForEachRow(rows, []any{&oid, &name}, func() error { out[oid] = name; return nil })
	if err != nil {
		return nil, fmt.Errorf("read the tables: %w", err)
	}
	return out, nil
}

// watcher looks at the locks of the migration from a second connection, many
// times a second.
type watcher struct {
	conn   *pgx.Conn
	pid    uint32 // the migration's server process
	tables map[uint32]string
	step   atomic.Int64 // the step that is running
	looked time.Time    // the last time

	// Filled while watching. Read them only after watch has returned.
	locks  map[int64]map[string]*seenLock
	waits  map[int64]map[waitKey]*Wait
	queued map[int64]queue // what the migration itself had to wait for
}

type queue struct {
	table   string
	longest time.Duration
}

type seenLock struct {
	mode        Mode
	first, last time.Time // of the latest period without a gap
	longest     time.Duration
	gaps        bool // somebody else could have the table in between
}

type waitKey struct {
	table string
	mode  Mode
}

const watchEvery = 20 * time.Millisecond

// The three parts are: locks that the migration has or wants, and requests that
// wait for the migration. A request that waits for a row does not say which
// table it is in, so we look at the table that the request is changing.
const watchQuery = `
WITH l AS MATERIALIZED (SELECT * FROM pg_locks)
SELECT 'has', relation, mode, 0::float8 FROM l
WHERE pid = $1 AND granted AND locktype = 'relation'
UNION ALL
SELECT 'wants', coalesce(relation, 0), mode, coalesce(extract(epoch FROM clock_timestamp() - waitstart), 0)::float8 FROM l
WHERE pid = $1 AND NOT granted
UNION ALL
SELECT 'blocks',
       coalesce(w.relation, (SELECT min(o.relation) FROM l o WHERE o.pid = w.pid AND o.locktype = 'relation' AND o.relation = ANY ($2)), 0),
       CASE w.locktype WHEN 'relation' THEN w.mode ELSE '' END,
       coalesce(extract(epoch FROM clock_timestamp() - w.waitstart), 0)::float8
FROM l w WHERE NOT w.granted AND w.pid <> $1 AND $1 = ANY (pg_blocking_pids(w.pid))`

// watch runs until done is closed.
func (w *watcher) watch(ctx context.Context, done <-chan struct{}) error {
	var oids []uint32
	for oid := range w.tables {
		oids = append(oids, oid)
	}
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return nil
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // the caller recognizes it
		case <-tick.C:
			if err := w.look(ctx, oids); err != nil {
				return fmt.Errorf("watch the locks: %w", err)
			}
		}
	}
}

func (w *watcher) look(ctx context.Context, oids []uint32) error {
	step, now := w.step.Load(), time.Now()
	blocked := map[waitKey]int{}
	rows, _ := w.conn.Query(ctx, watchQuery, w.pid, oids)
	var what, modeName string
	var oid uint32
	var seconds float64
	_, err := pgx.ForEachRow(rows, []any{&what, &oid, &modeName, &seconds}, func() error {
		table, known := w.tables[oid]
		mode, age := parseMode(modeName), time.Duration(seconds*float64(time.Second))
		if what == "wants" {
			if q := w.queued[step]; age > q.longest {
				w.queued[step] = queue{table, age}
			}
		}
		if !known {
			return nil
		}
		if what == "blocks" {
			key := waitKey{table, mode}
			blocked[key]++
			wait := child(w.waits, step, key, func() *Wait { return &Wait{Table: table, Mode: mode} })
			wait.Requests = max(wait.Requests, blocked[key])
			wait.Longest = max(wait.Longest, age)
			return nil
		}
		seen := child(w.locks, step, table, func() *seenLock { return &seenLock{first: now.Add(-age)} })
		if !seen.last.IsZero() && seen.last.Before(w.looked) {
			seen.first, seen.gaps = now.Add(-age), true
		}
		seen.mode, seen.last = max(seen.mode, mode), now
		seen.longest = max(seen.longest, now.Sub(seen.first))
		return nil
	})
	w.looked = now
	return err //nolint:wrapcheck // the caller adds the context
}

// child returns the entry of a map inside a map, and creates it if needed.
func child[A, B comparable, V any](m map[A]map[B]*V, a A, b B, create func() *V) *V {
	if m[a] == nil {
		m[a] = map[B]*V{}
	}
	if m[a][b] == nil {
		m[a][b] = create()
	}
	return m[a][b]
}

func (w *watcher) waitsOf(step int64) []Wait {
	var out []Wait
	for _, wait := range w.waits[step] {
		out = append(out, *wait)
	}
	slices.SortFunc(out, func(a, b Wait) int { return int(b.Longest - a.Longest) })
	return out
}
