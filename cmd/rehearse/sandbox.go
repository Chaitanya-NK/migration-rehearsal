package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"text/tabwriter"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

// sandbox starts a sandbox to explore, and destroys it on Ctrl+C.
func sandbox(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("sandbox", flag.ContinueOnError)
	schemaFile := flags.String("schema", "", "SQL file with the schema to load (default none)")
	rows := flags.Int64("rows", 10_000, "rows to create in each table")
	rate := flags.Int("traffic", 0, "requests per second to send (default none)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *rate > 0 && *schemaFile == "" {
		return errors.New("--traffic needs tables; add --schema")
	}

	return withSandbox(ctx, out, *schemaFile, *rows, func(box *docker.Sandbox) error {
		migrator, err := url.Parse(box.MigratorURL)
		if err != nil {
			return fmt.Errorf("read the sandbox address: %w", err)
		}
		password, _ := migrator.User.Password()
		_, _ = fmt.Fprintf(out, `To look inside, run this in another terminal:

  docker exec -it -e PGPASSWORD=%s %.12s psql -U %s %s

Press Ctrl+C to destroy it.
`, password, box.ContainerID, docker.Migrator, docker.Database)
		if *rate > 0 {
			return watchTraffic(ctx, out, box, *rate)
		}
		<-ctx.Done()
		return nil
	})
}

// withSandbox starts a sandbox, fills it, hands it to use, and always destroys it.
// Without a schema file it stays empty.
func withSandbox(ctx context.Context, out io.Writer, schemaFile string, rows int64, use func(*docker.Sandbox) error) (err error) {
	var schema []byte
	if schemaFile != "" {
		if schema, err = os.ReadFile(schemaFile); err != nil { //nolint:gosec // the user chose this file
			return fmt.Errorf("read the schema: %w", err)
		}
	}
	engine, err := docker.NewEngine()
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "Starting a sandbox. The first time, Docker may download PostgreSQL.")
	start := time.Now()
	box, err := docker.Start(ctx, engine, docker.DefaultOptions())
	if err != nil {
		return err
	}
	defer func() {
		_, _ = fmt.Fprintln(out, "\nDestroying the sandbox.")
		err = errors.Join(err, box.Close(ctx))
	}()
	if schema != nil {
		if err := fillSandbox(ctx, out, box, string(schema), rows); err != nil {
			return err
		}
	}
	_, _ = fmt.Fprintf(out, "Ready in %s.\n", time.Since(start).Round(10*time.Millisecond))
	return use(box)
}

func fillSandbox(ctx context.Context, out io.Writer, box *docker.Sandbox, schema string, rows int64) error {
	// The migrator loads the schema, so it owns the tables and may change them.
	if err := seed.LoadSchema(ctx, box.MigratorURL, schema); err != nil {
		return err
	}
	results, err := seed.Run(ctx, box.AdminURL, seed.Options{
		Rows: rows,
		Progress: func(table string, done, total int64) {
			_, _ = fmt.Fprintf(out, "  %s: %d of %d rows\n", table, done, total)
		},
	})
	if err != nil {
		return err
	}
	for _, r := range results {
		if r.Rows < rows {
			_, _ = fmt.Fprintf(out, "  %s has only %d rows, because its keys allow no more\n", r.Table, r.Rows)
		}
	}
	return nil
}

// watchTraffic sends traffic until Ctrl+C. It prints a line every second, and a
// summary at the end.
func watchTraffic(ctx context.Context, out io.Writer, box *docker.Sandbox, rate int) error {
	opts := traffic.DefaultOptions()
	opts.Rate = rate
	run, err := traffic.Start(ctx, box.MigratorURL, opts)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\nSending %d requests per second.\n", rate)

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case now := <-tick.C:
			s := run.Status()
			_, _ = fmt.Fprintf(out, "%s  %4d answered, %d failed, slowest %s\n", now.Format(time.TimeOnly), s.Finished, s.Failed, round(s.Slowest))
			for _, w := range s.Stuck {
				_, _ = fmt.Fprintf(out, "          STUCK: %s %s, %d requests, longest %s\n", w.Kind, w.Table, w.Requests, round(w.Longest))
			}
		}
	}

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "\nOPERATION\tREQUESTS\tFAILED\tMEDIAN\tP99\tMAX\tFIRST ERROR")
	for _, s := range traffic.Summarize(run.Stop(0)) {
		_, _ = fmt.Fprintf(w, "%s %s\t%d\t%d\t%s\t%s\t%s\t%s\n",
			s.Kind, s.Table, s.Requests, s.Failed, round(s.Median), round(s.P99), round(s.Max), s.FirstError)
	}
	return w.Flush()
}

func round(d time.Duration) time.Duration {
	if d > time.Second {
		return d.Round(10 * time.Millisecond)
	}
	return d.Round(100 * time.Microsecond)
}
