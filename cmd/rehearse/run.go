package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

// calm is how long the traffic runs before and after the migration.
const calm = 3 * time.Second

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

	return withSandbox(ctx, out, *schemaFile, *rows, func(box *docker.Sandbox) error {
		opts := traffic.DefaultOptions()
		opts.Rate = *rate
		load, err := traffic.Start(ctx, box.MigratorURL, opts)
		if err != nil {
			return err
		}
		defer load.Stop(0)
		if err := pause(ctx, calm); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "\nRunning the migration.")
		result, err := runner.Run(ctx, runner.Options{
			MigratorURL: box.MigratorURL, AdminURL: box.AdminURL, Statements: statements, OneTransaction: *one,
			OnStep: func(s runner.Statement) { _, _ = fmt.Fprintf(out, "  %s\n", oneLine(s.SQL)) },
		})
		if err != nil {
			return err
		}
		if err := pause(ctx, calm); err != nil {
			return err
		}
		return printSteps(out, result)
	})
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func printSteps(out io.Writer, result runner.Result) error {
	for i, s := range result.Steps {
		_, _ = fmt.Fprintf(out, "\n%d. %s\n   took %s", i+1, oneLine(s.SQL), round(s.Took))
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
	if result.Problem != "" {
		return errors.New("the migration failed: " + result.Problem)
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

// oneLine makes a statement fit on one line of the terminal.
func oneLine(sql string) string {
	text := []rune(strings.Join(strings.Fields(sql), " "))
	if len(text) > 100 {
		return string(text[:97]) + "..."
	}
	return string(text)
}
