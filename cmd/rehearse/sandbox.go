package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/docker"
)

// sandbox starts an empty sandbox to explore, and destroys it on Ctrl+C.
func sandbox(ctx context.Context, out io.Writer) (err error) {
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
