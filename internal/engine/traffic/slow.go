package traffic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// StartSlowQuery plays the part of a report that somebody runs at a bad moment: it
// uses every table, and takes this long. It stops nobody by itself. It returns when
// the query is running. Call stop when nobody needs it any more.
func StartSlowQuery(ctx context.Context, url string, lasts time.Duration) (stop func() error, err error) {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("connect for the slow query: %w", err)
	}
	defer func() {
		if err != nil {
			_ = conn.Close(ctx)
		}
	}()
	const query = `SELECT n.nspname, c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`
	rows, _ := conn.Query(ctx, query) // the error comes back from CollectRows
	tables, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (string, error) {
		var schema, name string
		err := row.Scan(&schema, &name)
		return pgx.Identifier{schema, name}.Sanitize(), err
	})
	if err != nil {
		return nil, fmt.Errorf("read the tables for the slow query: %w", err)
	}
	// This is the lock that every SELECT takes. The snapshot matters too: building an
	// index with CONCURRENTLY waits for everyone who has an older one.
	start := "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY"
	if len(tables) > 0 {
		start += "; LOCK TABLE " + strings.Join(tables, ", ") + " IN ACCESS SHARE MODE"
	}
	if _, err = conn.Exec(ctx, start+"; SELECT 1"); err != nil {
		return nil, fmt.Errorf("start the slow query: %w", err)
	}

	running, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := conn.Exec(running, fmt.Sprintf("SELECT pg_catalog.pg_sleep(%f); COMMIT", lasts.Seconds()))
		if running.Err() != nil {
			err = nil // somebody stopped it
		}
		// PostgreSQL ends the transaction when the connection is gone.
		done <- errors.Join(err, conn.Close(context.WithoutCancel(ctx)))
	}()
	return func() error {
		cancel()
		return <-done
	}, nil
}
