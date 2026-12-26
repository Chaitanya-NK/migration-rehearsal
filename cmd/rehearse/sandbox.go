package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
)

// sandbox starts a sandbox to explore, and destroys it on Ctrl+C.
func sandbox(ctx context.Context, args []string, out io.Writer) (err error) {
	flags := flag.NewFlagSet("sandbox", flag.ContinueOnError)
	schemaFile := flags.String("schema", "", "SQL file with the schema to load (default none)")
	rows := flags.Int64("rows", 10_000, "rows to create in each table")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var schema []byte
	if *schemaFile != "" {
		if schema, err = os.ReadFile(*schemaFile); err != nil {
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
		if err := fillSandbox(ctx, out, box, string(schema), *rows); err != nil {
			return err
		}
	}

	migrator, err := url.Parse(box.MigratorURL)
	if err != nil {
		return fmt.Errorf("read the sandbox address: %w", err)
	}
	password, _ := migrator.User.Password()
	_, _ = fmt.Fprintf(out, `Ready in %s. To look inside, run this in another terminal:

  docker exec -it -e PGPASSWORD=%s %.12s psql -U %s %s

Press Ctrl+C to destroy it.
`, time.Since(start).Round(10*time.Millisecond), password, box.ContainerID, docker.Migrator, docker.Database)
	<-ctx.Done()
	return nil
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
