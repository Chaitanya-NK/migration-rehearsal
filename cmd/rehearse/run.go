package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/pipeline"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/rewrite"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// rehearse runs a migration in a sandbox, under traffic.
func rehearse(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	schemaFile := flags.String("schema", "", "SQL file with the schema before the migration (required)")
	rows := flags.Int64("rows", 100_000, "rows to create in each table")
	sizesFile := flags.String("sizes", "", "JSON file with the rows of each table in production; --rows is then the most in any table")
	rate := flags.Int("traffic", 200, "requests per second to send")
	safer := flags.Bool("safer", false, "if the migration is risky, write a safer version and rehearse that too")
	one := flags.Bool("one-transaction", false, "run the whole file in one transaction, as many tools do")
	slow := flags.Duration("slow-query", 0, "run a slow query on every table for this long, such as 10s, when the migration starts")
	limits := verdict.DefaultLimits()
	flags.DurationVar(&limits.Risky, "risky", limits.Risky, "how long others may wait before it is risky")
	flags.DurationVar(&limits.Dangerous, "dangerous", limits.Dangerous, "how long others may wait before it is dangerous")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 || *schemaFile == "" {
		return errors.New("usage: rehearse run --schema schema.sql [options] migration.sql")
	}
	if limits.Risky <= 0 || limits.Risky > limits.Dangerous {
		return errors.New("--risky must be above zero, and not above --dangerous")
	}
	if *slow < 0 || *slow > rehearsal.MaxSlowQuery {
		return fmt.Errorf("--slow-query can be at most %s", rehearsal.MaxSlowQuery)
	}
	file, err := os.ReadFile(flags.Arg(0))
	if err != nil {
		return fmt.Errorf("read the migration: %w", err)
	}
	if _, err := runner.Split(string(file)); err != nil {
		return fmt.Errorf("read %s: %w", flags.Arg(0), err)
	}

	schema, err := os.ReadFile(*schemaFile)
	if err != nil {
		return fmt.Errorf("read the schema: %w", err)
	}

	sizes := map[string]int64{}
	if *sizesFile != "" {
		text, err := os.ReadFile(*sizesFile)
		if err != nil {
			return fmt.Errorf("read the sizes: %w", err)
		}
		if err := json.Unmarshal(text, &sizes); err != nil {
			return fmt.Errorf("read %s: %w", *sizesFile, err)
		}
	}

	in := pipeline.Input{
		Schema: string(schema), Migration: string(file), Rows: *rows, Sizes: sizes, TrafficRate: *rate, OneTransaction: *one, Limits: limits, SlowQuery: *slow,
		On: func(e pipeline.Event) {
			if e.Text != "" {
				_, _ = fmt.Fprintln(out, "  "+e.Text)
			}
		},
	}
	original, err := rehearseOnce(ctx, out, in)
	if err != nil {
		return err
	}
	if *safer && original.Report.Level > verdict.Note {
		if err := rehearseSafer(ctx, out, in, original); err != nil {
			return err
		}
	}
	if original.Report.Level == verdict.Dangerous {
		return errors.New("this migration is dangerous") // so that a CI job can stop
	}
	return nil
}

// rehearseOnce starts a new sandbox, so that every version meets the same data.
func rehearseOnce(ctx context.Context, out io.Writer, in pipeline.Input) (pipeline.Outcome, error) {
	var done pipeline.Outcome
	err := withSandbox(ctx, out, "", 0, func(box *docker.Sandbox) (err error) {
		in.AdminURL, in.MigratorURL = box.AdminURL, box.MigratorURL
		if done, err = pipeline.Run(ctx, in); err != nil {
			return err
		}
		printSteps(out, done.Migration)
		return printReport(out, done.Migration, done.Report)
	})
	return done, err
}

// rehearseSafer shows a safer version, rehearses it, and compares the two.
func rehearseSafer(ctx context.Context, out io.Writer, in pipeline.Input, original pipeline.Outcome) error {
	plan := original.Safer
	if plan.SQL == "" {
		_, _ = fmt.Fprintln(out, "\nThere is no safer version that we can write for you.")
		printNotes(out, "WHAT YOU CAN DO", plan.Advice)
		return nil
	}
	_, _ = fmt.Fprintf(out, "\nSAFER VERSION\n\n%s", plan.SQL)
	printNotes(out, "WHAT IS DIFFERENT", plan.Changes)
	printNotes(out, "WHAT YOU STILL HAVE TO SOLVE", plan.Advice)
	_, _ = fmt.Fprintln(out, "\nRehearsing the safer version.")

	in.Migration, in.OneTransaction = plan.SQL, false
	better, err := rehearseOnce(ctx, out, in)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "\n\tORIGINAL\tSAFER")
	_, _ = fmt.Fprintf(w, "verdict\t%s\t%s\n", original.Report.Level, better.Report.Level)
	_, _ = fmt.Fprintf(w, "slowest request\t%s\t%s\n", round(slowest(original.Report)), round(slowest(better.Report)))
	_, _ = fmt.Fprintf(w, "requests in trouble\t%d\t%d\n", inTrouble(original.Report), inTrouble(better.Report))
	_, _ = fmt.Fprintf(w, "migration time\t%s\t%s\n", round(original.Migration.Took), round(better.Migration.Took))
	return w.Flush()
}

func printNotes(out io.Writer, title string, notes []rewrite.Note) {
	if len(notes) == 0 {
		return
	}
	_, _ = fmt.Fprintf(out, "\n%s\n", title)
	for _, n := range notes {
		where := ""
		if n.Line > 0 {
			where = fmt.Sprintf("line %d: ", n.Line)
		}
		_, _ = fmt.Fprintf(out, "  %s%s\n", where, n.Text)
	}
}

func slowest(report verdict.Report) time.Duration {
	var out time.Duration
	for _, i := range report.Impact {
		out = max(out, i.During.Max)
	}
	return out
}

func inTrouble(report verdict.Report) int {
	count := 0
	for _, i := range report.Impact {
		for _, t := range i.Troubles {
			count += t.Requests
		}
	}
	return count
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
