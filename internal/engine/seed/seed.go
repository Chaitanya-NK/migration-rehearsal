package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const batch = 100_000

// Options say how much data to create.
type Options struct {
	Rows   int64            // for every table that Tables does not name
	Tables map[string]int64 // by name, or schema.name outside public
	// Sizes are the rows in production, by the same names. If there are any, a table gets
	// its real size, or Rows if that is less. Names that we do not know are fine.
	Sizes    map[string]int64
	Shrink   int64 // divide the rows of every table by this; 0 means 1
	Progress func(table string, done, total int64)
}

// Result is the number of rows that a table received. It can be lower than
// requested, when a unique key does not have enough different values.
type Result struct {
	Table  string
	Rows   int64
	Wanted int64
}

// Run fills every table. adminURL must belong to a superuser.
func Run(ctx context.Context, adminURL string, opts Options) ([]Result, error) {
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return nil, fmt.Errorf("connect to create data: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	tables, err := readSchema(ctx, conn)
	if err != nil {
		return nil, err
	}
	if err := opts.validate(tables); err != nil {
		return nil, err
	}
	p, err := makePlan(tables, opts.rowsFor)
	if err != nil {
		return nil, err
	}

	// The rows fit their foreign keys by design, so Postgres need not look up each
	// one. This also keeps the user's own triggers quiet, and lets tables that
	// point at each other load in any order.
	if _, err := conn.Exec(ctx, "SET session_replication_role = replica; SET synchronous_commit = off"); err != nil {
		return nil, fmt.Errorf("prepare the connection: %w", err)
	}
	results := make([]Result, 0, len(tables))
	for _, t := range tables {
		if err := fill(ctx, conn, t, p.rows[t], opts.Progress); err != nil {
			return nil, fmt.Errorf("fill %s: %w", t.label(), explain(err))
		}
		results = append(results, Result{Table: t.label(), Rows: p.rows[t], Wanted: opts.rowsFor(t)})
	}

	// Leave the database as settled as one that has been running for a while.
	for _, sql := range []string{"VACUUM (ANALYZE)", "CHECKPOINT"} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			return nil, fmt.Errorf("settle the database: %w", err)
		}
	}
	return results, nil
}

func (o Options) validate(tables []*table) error {
	known := map[string]bool{}
	for _, t := range tables {
		known[t.label()] = true
	}
	var errs []error
	if o.Rows < 0 {
		errs = append(errs, errors.New("the number of rows cannot be negative"))
	}
	for name, n := range o.Tables {
		if !known[name] {
			errs = append(errs, fmt.Errorf("the schema has no table called %q", name))
		}
		if n < 0 {
			errs = append(errs, fmt.Errorf("the number of rows for %q cannot be negative", name))
		}
	}
	return errors.Join(errs...)
}

func (o Options) rowsFor(t *table) int64 {
	if n, ok := o.Tables[t.label()]; ok {
		return n
	}
	n := o.Rows
	if len(o.Sizes) > 0 {
		// One that is not in the list is new, or was never counted. Without any rows, the
		// tables that point at it would be empty too.
		n = min(max(o.Sizes[t.label()], few), n)
	}
	return max(n/max(o.Shrink, 1), min(n, few))
}

const few = 100

func fill(ctx context.Context, conn *pgx.Conn, t *table, total int64, progress func(string, int64, int64)) error {
	sql := insert(t)
	for done := int64(0); done < total; {
		next := min(done+batch, total)
		if _, err := conn.Exec(ctx, sql, done+1, next); err != nil {
			return err //nolint:wrapcheck // the caller adds the table's name
		}
		done = next
		if progress != nil {
			progress(t.label(), done, total)
		}
	}
	// New rows must not reuse the numbers that we handed out.
	for _, c := range t.columns {
		if c.sequence == "" || total == 0 {
			continue
		}
		reset := fmt.Sprintf("SELECT setval($1::text::regclass, (SELECT max(%s) FROM %s))", quote(c.name), t.name.Sanitize())
		if _, err := conn.Exec(ctx, reset, c.sequence); err != nil {
			return fmt.Errorf("move the sequence of %s: %w", c.name, err)
		}
	}
	return nil
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

// explain adds the reason, when the schema has a rule that we did not understand.
func explain(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName != "" {
		return fmt.Errorf("the generated rows break the rule %s, which is not supported yet: %w", pgErr.ConstraintName, err)
	}
	return err
}
