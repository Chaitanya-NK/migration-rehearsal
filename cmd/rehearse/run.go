package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/pipeline"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// rehearse runs a migration in a sandbox, under traffic.
func rehearse(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	schemaFile := flags.String("schema", "", "SQL file with the schema before the migration (required)")
	rows := flags.Int64("rows", 100_000, "rows to create in each table")
	rate := flags.Int("traffic", 200, "requests per second to send")
	one := flags.Bool("one-transaction", false, "run the whole file in one transaction, as many tools do")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *schemaFile == "" {
		return errors.New("usage: rehearse run --schema schema.sql [options] migration.sql")
	}
	file, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return fmt.Errorf("read the migration: %w", err)
	}
	statements, err := runner.Split(string(file))
	if err != nil {
		return fmt.Errorf("read %s: %w", flags.Arg(0), err)
	}

	schema, err := os.ReadFile(*schemaFile)
	if err != nil {
		return fmt.Errorf("read the schema: %w", err)
	}

	return withSandbox(ctx, out, "", 0, func(box *docker.Sandbox) error {
		done, err := pipeline.Run(ctx, pipeline.Input{
			AdminURL: box.AdminURL, MigratorURL: box.MigratorURL, Schema: string(schema), Statements: statements,
			Rows: *rows, TrafficRate: *rate, OneTransaction: *one,
			On: func(e pipeline.Event) {
				if e.Text != "" {
					_, _ = fmt.Fprintln(out, "  "+e.Text)
				}
			},
		})
		if err != nil {
			return err
		}
		printSteps(out, done.Migration)
		return printReport(out, done.Migration, done.Report)
	})
}

func printSteps(out io.Writer, result runner.Result) {
	for i, s := range result.Steps {
		_, _ = fmt.Fprintf(out, "\n%d. %s\n   took %s", i+1, pipeline.OneLine(s.SQL), round(s.Took))
		if s.Queued > 0 {
			_, _ = fmt.Fprintf(out, ", of which %s waiting for a lock", round(s.Queued))
		}
		_, _ = fmt.Fprintln(out)
		for _, l := range s.Locks {
			_, _ = fmt.Fprintf(out, "   locks %s for %s: %s, which stops %s\n", l.Table, round(l.For), l.Mode, stops(l.Mode))
		}
		for _, w := range s.Waits {
			what := w.Mode.String()
			if w.Mode == 0 {
				what = "a row"
			}
			_, _ = fmt.Fprintf(out, "   MADE OTHERS WAIT: %d requests on %s, up to %s, for %s\n", w.Requests, w.Table, round(w.Longest), what)
		}
	}
}

// printReport returns an error for a dangerous migration, so that the command
// fails and a CI job can stop.
func printReport(out io.Writer, result runner.Result, report verdict.Report) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "\nREQUESTS\tUSUALLY (P99)\tDURING (SLOWEST)\tFAILED")
	for _, i := range report.Impact {
		during := "-"
		if i.During.Requests > 0 {
			during = round(i.During.Max).String()
		}
		_, _ = fmt.Fprintf(w, "%s %s\t%s\t%s\t%d\n", i.Kind, i.Table, round(i.Before.P99), during, i.Broken)
	}
	if err := w.Flush(); err != nil {
		return err
	}

	_, _ = fmt.Fprintf(out, "\nVERDICT: %s\n", report.Level)
	for _, f := range report.Findings {
		_, _ = fmt.Fprintf(out, "\n  %s", f.Level)
		if f.Step >= 0 {
			_, _ = fmt.Fprintf(out, "  %s", pipeline.OneLine(result.Steps[f.Step].SQL))
		}
		_, _ = fmt.Fprintf(out, "\n  %s\n", f.Text)
	}
	if report.Level == verdict.Dangerous {
		return errors.New("this migration is dangerous")
	}
	return nil
}

func stops(m runner.Mode) string {
	switch {
	case m.BlocksReads():
		return "reads and writes"
	case m.BlocksWrites():
		return "writes"
	default:
		return "neither reads nor writes"
	}
}
