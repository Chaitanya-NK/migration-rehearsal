// Package rehearser connects the engine to a Docker sandbox. It implements
// app.Rehearser.
package rehearser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/pipeline"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/rewrite"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// Rehearser runs each rehearsal in a sandbox of its own.
type Rehearser struct {
	engine *docker.Engine
	owner  string
	memory int64
}

// New returns a Rehearser that uses this Docker engine. The owner tells its
// sandboxes apart from others on the same machine. Each one may use this much memory,
// in bytes.
func New(engine *docker.Engine, owner string, memory int64) Rehearser {
	return Rehearser{engine: engine, owner: owner, memory: memory}
}

// Clean removes the sandboxes that this owner left behind.
func (r Rehearser) Clean(ctx context.Context) error {
	if _, err := docker.RemoveLeftovers(ctx, r.engine, r.owner); err != nil {
		return fmt.Errorf("clean up: %w", err)
	}
	return nil
}

// Ready reports whether Docker answers.
func (r Rehearser) Ready(ctx context.Context) error {
	if err := r.engine.Ping(ctx); err != nil {
		return fmt.Errorf("check docker: %w", err)
	}
	return nil
}

// Rehearse runs the whole rehearsal, and always removes the sandbox.
func (r Rehearser) Rehearse(ctx context.Context, spec rehearsal.Spec, on func(rehearsal.Event)) (rehearsal.Report, error) {
	if _, err := runner.Split(spec.MigrationSQL); err != nil { // before we start a sandbox for nothing
		return rehearsal.Report{}, &rehearsal.UnusableError{Text: "The migration cannot be read: " + err.Error()}
	}
	on(rehearsal.Event{
		At: time.Now(), Stage: rehearsal.StageSandbox, Text: fmt.Sprintf("Starting PostgreSQL %d in a sandbox.", spec.Settings.PostgresVersion),
	})
	out, err := r.run(ctx, spec, 1, func(e pipeline.Event) { on(toEvent(e)) })
	if err != nil {
		return rehearsal.Report{}, err
	}
	report := toReport(out, spec.Settings.TableSizes)
	table, rows, sized := pipeline.MainTable(out), spec.Settings.Rows, len(spec.Settings.TableSizes) > 0
	if sized {
		rows = table.Rows
	}
	if !spec.Settings.TwoSizes || rows < enoughRows || out.Migration.Problem != "" {
		return report, nil
	}

	fewer := rows / shrink
	on(rehearsal.Event{
		At: time.Now(), Stage: rehearsal.StageRecovery, Text: fmt.Sprintf("Running it again with %d rows, to see how the time grows.", fewer),
	})
	small, err := r.run(ctx, spec, shrink, func(pipeline.Event) {})
	switch {
	case ctx.Err() != nil:
		return rehearsal.Report{}, err
	case err != nil: // the main result is still good
		on(rehearsal.Event{At: time.Now(), Stage: rehearsal.StageRecovery, Text: "The second size did not work, so there is no estimate."})
	default:
		growth := pipeline.Compare(small.Migration, fewer, out.Migration, rows)
		report.Growth = &rehearsal.Growth{
			SmallerRows: fewer, Rows: rows, BlockedMs: ms(growth.Blocked), MigrationMs: ms(growth.Took),
			BlockedMsPerMillion: ms(growth.BlockedPerMillion), MigrationMsPerMillion: ms(growth.TookPerMillion),
		}
		if sized {
			report.Growth.Table, report.Growth.RealRows = table.Table, spec.Settings.TableSizes[table.Table]
		}
	}
	return report, nil
}

// shrink is how much smaller the tables of the second run are.
const shrink = 5

// enoughRows is the smallest table that tells us something about large ones.
const enoughRows = 10_000

// run does everything once, in a new sandbox. The tables are this many times smaller.
func (r Rehearser) run(ctx context.Context, spec rehearsal.Spec, smaller int64, on func(pipeline.Event)) (_ pipeline.Outcome, err error) {
	opts := docker.DefaultOptions()
	opts.Owner = r.owner
	opts.MemoryBytes = r.memory
	opts.PostgresVersion = spec.Settings.PostgresVersion
	box, err := docker.Start(ctx, r.engine, opts)
	if err != nil {
		return pipeline.Outcome{}, fmt.Errorf("start the sandbox: %w", err)
	}
	defer func() { err = errors.Join(err, box.Close(ctx)) }()

	out, err := pipeline.Run(ctx, pipeline.Input{
		AdminURL: box.AdminURL, MigratorURL: box.MigratorURL, Schema: spec.SchemaSQL, Migration: spec.MigrationSQL,
		Rows: spec.Settings.Rows, Sizes: spec.Settings.TableSizes, Shrink: smaller,
		TrafficRate: spec.Settings.TrafficRate, OneTransaction: spec.Settings.OneTransaction,
		Limits: verdict.Limits{
			Risky:     time.Duration(spec.Settings.RiskyMs) * time.Millisecond,
			Dangerous: time.Duration(spec.Settings.DangerousMs) * time.Millisecond,
		},
		SlowQuery: time.Duration(spec.Settings.SlowQuerySeconds) * time.Second,
		On:        on,
	})
	var bad *pipeline.InputError
	if errors.As(err, &bad) {
		return out, &rehearsal.UnusableError{Text: "This schema cannot be rehearsed: " + bad.Error()}
	}
	if err != nil {
		return out, fmt.Errorf("rehearse: %w", err)
	}
	return out, nil
}

func toEvent(e pipeline.Event) rehearsal.Event {
	out := rehearsal.Event{At: time.Now(), Stage: rehearsal.Stage(e.Stage), Text: e.Text}
	if e.Traffic == nil {
		return out
	}
	out.Traffic = &rehearsal.Traffic{
		Answered: e.Traffic.Finished - e.Traffic.Failed, Failed: e.Traffic.Failed, SlowestMs: ms(e.Traffic.Slowest),
		Stuck: make([]rehearsal.Stuck, 0, len(e.Traffic.Stuck)),
	}
	for _, s := range e.Traffic.Stuck {
		out.Traffic.Stuck = append(out.Traffic.Stuck, rehearsal.Stuck{
			Kind: string(s.Kind), Table: s.Table, Requests: s.Requests, LongestMs: ms(s.Longest),
		})
	}
	return out
}

func toReport(out pipeline.Outcome, sizes rehearsal.TableSizes) rehearsal.Report {
	report := rehearsal.Report{
		Verdict:    rehearsal.Verdict(strings.ToLower(out.Report.Level.String())),
		Findings:   make([]rehearsal.Finding, 0, len(out.Report.Findings)),
		Statements: make([]rehearsal.StatementReport, 0, len(out.Migration.Steps)),
		Requests:   make([]rehearsal.RequestReport, 0, len(out.Report.Impact)),
		Tables:     make([]rehearsal.TableReport, 0, len(out.Tables)),
	}
	for _, f := range out.Report.Findings {
		report.Findings = append(report.Findings, rehearsal.Finding{
			Level: strings.ToLower(f.Level.String()), Statement: f.Step + 1, Text: f.Text,
		})
	}
	for _, s := range out.Migration.Steps {
		report.Statements = append(report.Statements, toStatement(s))
	}
	for _, i := range out.Report.Impact {
		report.Requests = append(report.Requests, rehearsal.RequestReport{
			Kind: string(i.Kind), Table: i.Table, UsualMs: ms(i.Before.P99), SlowestMs: ms(i.During.Max), Failed: i.Broken,
			Troubles: toTroubles(i.Troubles),
		})
	}
	for _, t := range out.Tables {
		report.Tables = append(report.Tables, rehearsal.TableReport{Name: t.Table, Rows: t.Rows, RealRows: sizes[t.Table]})
	}
	report.Safer = toSafer(out.Safer)
	report.SlowQueryMs = ms(out.Migration.SlowQuery)
	return report
}

func toSafer(plan rewrite.Plan) *rehearsal.Safer {
	if plan.SQL == "" && len(plan.Advice) == 0 {
		return nil
	}
	notes := func(in []rewrite.Note) []rehearsal.Note {
		out := make([]rehearsal.Note, 0, len(in))
		for _, n := range in {
			out = append(out, rehearsal.Note{Line: n.Line, Text: n.Text})
		}
		return out
	}
	return &rehearsal.Safer{SQL: plan.SQL, Changes: notes(plan.Changes), Advice: notes(plan.Advice)}
}

func toTroubles(troubles []verdict.Trouble) []rehearsal.Trouble {
	out := make([]rehearsal.Trouble, 0, len(troubles))
	for _, t := range troubles {
		kind := "waited"
		if t.Failed {
			kind = "failed"
		}
		out = append(out, rehearsal.Trouble{Kind: kind, FromMs: ms(t.From), ToMs: ms(t.To), Requests: t.Requests, LongestMs: ms(t.Longest)})
	}
	return out
}

func toStatement(s runner.Step) rehearsal.StatementReport {
	out := rehearsal.StatementReport{
		SQL: s.SQL, Line: s.Line, StartedMs: ms(s.At), TookMs: ms(s.Took), QueuedMs: ms(s.Queued),
		Locks: make([]rehearsal.LockReport, 0, len(s.Locks)),
		Waits: make([]rehearsal.WaitReport, 0, len(s.Waits)),
	}
	for _, l := range s.Locks {
		out.Locks = append(out.Locks, rehearsal.LockReport{
			Table: l.Table, Mode: l.Mode.String(), BlocksReads: l.Mode.BlocksReads(), BlocksWrites: l.Mode.BlocksWrites(), HeldMs: ms(l.For),
		})
	}
	for _, w := range s.Waits {
		wanted := w.Mode.String()
		if w.Mode == 0 {
			wanted = "a row"
		}
		out.Waits = append(out.Waits, rehearsal.WaitReport{Table: w.Table, For: wanted, LongestMs: ms(w.Longest)})
	}
	return out
}

// ms keeps one digit after the point, which is as exact as we can be.
func ms(d time.Duration) float64 { return float64(d.Round(100*time.Microsecond).Microseconds()) / 1000 }
