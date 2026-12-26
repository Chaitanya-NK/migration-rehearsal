// Package pipeline runs a whole rehearsal: data, traffic, migration and verdict.
package pipeline

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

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
	Statements     []runner.Statement
	Rows           int64
	TrafficRate    int
	OneTransaction bool
	// Say receives one line at a time about what is going on.
	Say func(line string)
}

// Outcome is all that we learned.
type Outcome struct {
	Tables    []seed.Result
	Migration runner.Result
	Report    verdict.Report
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
	// Until the traffic runs, a failure comes from the schema, unless we were stopped.
	blame := func(err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &InputError{err}
	}

	in.Say("Loading the schema.")
	// The migrator loads the schema, so it owns the tables and may change them.
	if err := seed.LoadSchema(ctx, in.MigratorURL, in.Schema); err != nil {
		return out, blame(err)
	}
	var err error
	out.Tables, err = seed.Run(ctx, in.AdminURL, seed.Options{
		Rows: in.Rows,
		Progress: func(table string, done, total int64) {
			in.Say(fmt.Sprintf("Filling %s: %d of %d rows.", table, done, total))
		},
	})
	if err != nil {
		return out, blame(err)
	}
	for _, t := range out.Tables {
		if t.Rows < in.Rows {
			in.Say(fmt.Sprintf("%s has only %d rows, because its keys allow no more.", t.Table, t.Rows))
		}
	}

	opts := traffic.DefaultOptions()
	opts.Rate = in.TrafficRate
	load, err := traffic.Start(ctx, in.MigratorURL, opts)
	if err != nil {
		return out, blame(err)
	}
	samples := sync.OnceValue(func() []traffic.Sample { return load.Stop(grace) })
	defer samples()
	in.Say(fmt.Sprintf("Sending %d requests per second.", in.TrafficRate))
	if err := pause(ctx, calm); err != nil {
		return out, err
	}
	out.Migration, err = runner.Run(ctx, runner.Options{
		MigratorURL: in.MigratorURL, AdminURL: in.AdminURL, Statements: in.Statements, OneTransaction: in.OneTransaction,
		OnStep: func(s runner.Statement) { in.Say("Running " + OneLine(s.SQL)) },
	})
	if err != nil {
		return out, fmt.Errorf("run the migration: %w", err)
	}
	in.Say("The migration has ended. Watching the traffic a little longer.")
	if err := pause(ctx, calm); err != nil {
		return out, err
	}
	out.Report = verdict.Judge(out.Migration, load.Started(), samples())
	return out, nil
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
