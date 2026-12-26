package rewrite

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Facts are what the rules need to know about the database, as it was before
// the migration.
type Facts struct {
	Tables map[string]Table // "orders", or "billing.invoices" outside the public schema
	Names  map[string]bool  // of all constraints and indexes
}

// Table is one table.
type Table struct {
	Key         []string        // the columns of the primary key; empty if there is none
	NotNull     map[string]bool // columns that are NOT NULL already
	Partitioned bool
}

const factsQuery = `
SELECT CASE n.nspname WHEN 'public' THEN '' ELSE n.nspname || '.' END || c.relname, c.relkind = 'p',
       ARRAY(SELECT a.attname::text FROM pg_index i
             CROSS JOIN LATERAL unnest(i.indkey[0:i.indnkeyatts - 1]) WITH ORDINALITY AS k(number, position)
             JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.number
             WHERE i.indrelid = c.oid AND i.indisprimary ORDER BY k.position),
       ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid = c.oid AND attnum > 0 AND attnotnull AND NOT attisdropped)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`

const namesQuery = `SELECT conname::text FROM pg_constraint UNION SELECT relname::text FROM pg_class`

// ReadFacts looks at the database. Call it before the migration.
func ReadFacts(ctx context.Context, url string) (Facts, error) {
	facts := Facts{Tables: map[string]Table{}, Names: map[string]bool{}}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return facts, fmt.Errorf("connect to read the tables: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	var name string
	var partitioned bool
	var key, notNull []string
	rows, _ := conn.Query(ctx, factsQuery) // the error comes back from ForEachRow
	_, err = pgx.ForEachRow(rows, []any{&name, &partitioned, &key, &notNull}, func() error {
		facts.Tables[name] = Table{Key: append([]string{}, key...), NotNull: set(notNull), Partitioned: partitioned}
		return nil
	})
	if err != nil {
		return facts, fmt.Errorf("read the tables: %w", err)
	}
	rows, _ = conn.Query(ctx, namesQuery)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return facts, fmt.Errorf("read the names of constraints: %w", err)
	}
	facts.Names = set(names)
	return facts, nil
}

func set(names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		out[name] = true
	}
	return out
}
