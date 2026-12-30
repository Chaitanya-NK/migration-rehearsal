// Package pipeline runs a whole rehearsal: data, traffic, migration and verdict.
package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/rewrite"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// Input is everything that a rehearsal needs. The database must be empty.
type Input struct {
	AdminURL       string // a superuser, for our own work
	MigratorURL    string // for the schema, the traffic and the migration
	Schema         string
	Migration      string           // the whole file
	Rows           int64            // in each table; with Sizes, the most in any table
	Sizes          map[string]int64 // the rows of each table in production; see seed.Options
	Shrink         int64            // divide the rows of every table by this
	TrafficRate    int
	OneTransaction bool
	Limits         verdict.Limits
	// SlowQuery is how long somebody else runs a slow query on every table, from just
	// before the migration on. 0 means that nobody does.
	SlowQuery time.Duration
	// On receives everything that happens. It must return quickly, and it can be
	// called by two goroutines at once.
	On func(Event)
}

// Stage is a part of the rehearsal.
type Stage string

// The stages, in order.
const (
	StageData      Stage = "data"
	StageBaseline  Stage = "baseline"
	StageMigration Stage = "migration"
	StageRecovery  Stage = "recovery"
)

// Event has a line of text, or a report about the traffic of the last second.
type Event struct {
	Stage   Stage
	Text    string
	Traffic *traffic.Status
}

// Outcome is all that we learned.
type Outcome struct {
	Tables    []seed.Result
	Migration runner.Result
	Report    verdict.Report
	Safer     rewrite.Plan // empty if the migration is safe, or fails
}

// InputError means that we cannot rehearse this schema, and that trying again
// will not help.
type InputError struct{ Err error }

func (e *InputError) Error() string { return e.Err.Error() }
func (e *InputError) Unwrap() error { return e.Err }

const (
	calm  = 3 * time.Second  // how long the traffic runs before and after the migration
	grace = 10 * time.Second // how long the last requests may take
)

// Run rehearses a migration. A migration that fails is a normal outcome.
func Run(ctx context.Context, in Input) (Outcome, error) {
	var out Outcome
	var stage atomic.Value
	enter := func(s Stage) { stage.Store(s) }
	say := func(format string, args ...any) {
		in.On(Event{Stage: stage.Load().(Stage), Text: fmt.Sprintf(format, args...)}) //nolint:forcetypeassert // enter stores nothing else
	}
	// Until the traffic runs, a failure comes from the schema, unless we were stopped.
	blame := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &InputError{err}
	}

	statements, err := runner.Split(in.Migration)
	if err != nil {
		return out, &InputError{fmt.Errorf("read the migration: %w", err)}
	}
	enter(StageData)
	say("Loading the schema.")
	// The migrator loads the schema, so it owns the tables and may change them.
	if err := seed.LoadSchema(ctx, in.MigratorURL, in.Schema); err != nil {
		return out, blame(err)
	}
	facts, err := rewrite.ReadFacts(ctx, in.AdminURL)
	if err != nil {
		return out, blame(err)
	}
	out.Tables, err = seed.Run(ctx, in.AdminURL, seed.Options{
		Rows: in.Rows, Sizes: in.Sizes, Shrink: in.Shrink,
		Progress: func(table string, done, total int64) {
			say("Filling %s: %d of %d rows.", table, done, total)
		},
	})
	if err != nil {
		return out, blame(err)
	}
	for _, t := range out.Tables {
		if t.Rows < t.Wanted {
			say("%s has only %d rows, because its keys allow no more.", t.Table, t.Rows)
		}
	}

	if unknown := missing(in.Sizes, out.Tables); len(unknown) > 0 {
		say("The schema does not have %d of the tables that you gave us a size for, such as %s.", len(unknown), unknown[0])
	}

	opts := traffic.DefaultOptions()
	opts.Rate = in.TrafficRate
	load, err := traffic.Start(ctx, in.MigratorURL, opts)
	if err != nil {
		return out, blame(err)
	}
	samples := sync.OnceValue(func() []traffic.Sample { return load.Stop(grace) })
	defer samples()
	enter(StageBaseline)
	say("Sending %d requests per second.", in.TrafficRate)
	stopReporting := every(time.Second, func() {
		status := load.Status()
		in.On(Event{Stage: stage.Load().(Stage), Traffic: &status}) //nolint:forcetypeassert // see say
	})
	defer stopReporting()
	if err := pause(ctx, calm); err != nil {
		return out, err
	}
	enter(StageMigration)
	if in.SlowQuery > 0 {
		say("Somebody starts a slow query. It uses every table for %s.", in.SlowQuery)
		stop, err := traffic.StartSlowQuery(ctx, in.MigratorURL, in.SlowQuery)
		if err != nil {
			return out, fmt.Errorf("be the slow query: %w", err)
		}
		defer func() { _ = stop() }()
	}
	slowUntil := time.Now().Add(in.SlowQuery)
	out.Migration, err = runner.Run(ctx, runner.Options{
		MigratorURL: in.MigratorURL, AdminURL: in.AdminURL, Statements: statements, OneTransaction: in.OneTransaction,
		OnStep: func(s runner.Statement) { say("Running %s", OneLine(s.SQL)) },
	})
	if err != nil {
		return out, fmt.Errorf("run the migration: %w", err)
	}
	if in.SlowQuery > 0 {
		out.Migration.SlowQuery = max(slowUntil.Sub(out.Migration.Start), 0)
	}
	enter(StageRecovery)
	say("The migration has ended. Watching the traffic a little longer.")
	if err := pause(ctx, calm); err != nil {
		return out, err
	}
	stopReporting()
	out.Report = verdict.Judge(out.Migration, load.Started(), samples(), in.Limits)
	if out.Migration.Problem == "" && out.Report.Level > verdict.Note {
		wait := time.Duration(0)
		if in.SlowQuery > 0 {
			wait = in.Limits.Risky / 2 // so that nobody notices
		}
		out.Safer, err = rewrite.Safer(in.Migration, out.Migration.Steps, facts, wait)
		if err != nil { // PostgreSQL accepted something that our parser does not know
			out.Safer.Advice = []rewrite.Note{{Text: "We cannot suggest a safer version, because we cannot " + err.Error() + "."}}
		}
	}
	return out, nil
}

// missing returns the names that no table has, in order.
func missing(sizes map[string]int64, tables []seed.Result) []string {
	var out []string
	for name := range sizes {
		if !slices.ContainsFunc(tables, func(t seed.Result) bool { return t.Table == name }) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// every calls f again and again, until the function that it returns is called.
func every(d time.Duration, f func()) (stop func()) {
	done := make(chan struct{})
	var running sync.WaitGroup
	running.Go(func() {
		tick := time.NewTicker(d)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				f()
			}
		}
	})
	return sync.OnceFunc(func() {
		close(done)
		running.Wait()
	})
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err() //nolint:wrapcheck // the caller recognizes it
	case <-time.After(d):
		return nil
	}
}

// OneLine makes a statement fit on one line.
func OneLine(sql string) string {
	text := []rune(strings.Join(strings.Fields(sql), " "))
	if len(text) > 100 {
		return string(text[:97]) + "..."
	}
	return string(text)
}
