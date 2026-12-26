// Package traffic plays the part of an application that keeps using the database.
package traffic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Kind tells reads and writes apart, because most locks stop only one of them.
type Kind string

// The kinds of request that we send.
const (
	Read  Kind = "read"
	Write Kind = "write"
)

// Operation is one kind of request to one table.
type Operation struct {
	Kind  Kind
	Table string
}

type statement struct {
	Operation
	sql   string
	keys  [][]any
	slots chan struct{} // see Options.Connections
}

const tablesQuery = `
SELECT n.nspname, c.relname, greatest(c.reltuples, 1)::float8,
       k.names, k.types,
       array_agg(a.attname::text ORDER BY a.attnum),
       coalesce(array_agg(a.attname::text ORDER BY a.attnum) FILTER (
           WHERE a.attgenerated = '' AND a.attidentity <> 'a' AND a.attname <> ALL (k.names)), '{}')
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
JOIN LATERAL (
    SELECT array_agg(p.attname::text ORDER BY p.attnum) AS names,
           array_agg(format_type(p.atttypid, p.atttypmod) ORDER BY p.attnum) AS types
    FROM pg_index i JOIN pg_attribute p ON p.attrelid = i.indrelid AND p.attnum = ANY (i.indkey[0:i.indnkeyatts - 1])
    WHERE i.indrelid = c.oid AND i.indisprimary
) k ON k.names IS NOT NULL
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
GROUP BY n.nspname, c.relname, c.reltuples, k.names, k.types
ORDER BY n.nspname, c.relname`

// makeStatements prepares a read and a write for every table that has a primary
// key and rows. Both name their columns, as an application does, so they fail if
// the migration removes or renames one.
func makeStatements(ctx context.Context, pool *pgxpool.Pool) ([]*statement, error) {
	type table struct {
		Schema, Name    string
		Rows            float64
		Keys, KeyTypes  []string
		Columns, Change []string
	}
	rows, _ := pool.Query(ctx, tablesQuery) // the error comes back from CollectRows
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
	if err != nil {
		return nil, fmt.Errorf("read the tables: %w", err)
	}

	var out []*statement
	for _, t := range tables {
		name, label := pgx.Identifier{t.Schema, t.Name}.Sanitize(), t.Name
		if t.Schema != "public" {
			label = t.Schema + "." + t.Name
		}
		keys, err := sampleKeys(ctx, pool, name, t.Keys, t.Rows)
		if err != nil {
			return nil, err
		}
		if len(keys) == 0 {
			continue
		}
		var match, change []string
		for i, key := range t.Keys {
			match = append(match, fmt.Sprintf("%s = $%d::text::%s", quote(key), i+1, t.KeyTypes[i]))
		}
		for _, c := range t.Change {
			change = append(change, quote(c)+" = "+quote(c)) // a real write that keeps the data
		}
		where := " WHERE " + strings.Join(match, " AND ")
		out = append(out, &statement{
			Operation: Operation{Read, label}, keys: keys,
			sql: "SELECT " + quoteAll(t.Columns) + " FROM " + name + where,
		})
		if len(change) > 0 {
			out = append(out, &statement{
				Operation: Operation{Write, label}, keys: keys,
				sql: "UPDATE " + name + " SET " + strings.Join(change, ", ") + where,
			})
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no table has both a primary key and rows, so there is nothing to send traffic to")
	}
	return out, nil
}

// sampleKeys picks about 1000 rows from all over the table, the same on every run.
func sampleKeys(ctx context.Context, pool *pgxpool.Pool, table string, columns []string, rowCount float64) ([][]any, error) {
	var texts []string
	for _, c := range columns {
		texts = append(texts, quote(c)+"::text")
	}
	percent := min(100, 1000/rowCount*100)
	rows, _ := pool.Query(ctx, fmt.Sprintf("SELECT %s FROM %s TABLESAMPLE BERNOULLI (%f) REPEATABLE (1)",
		strings.Join(texts, ", "), table, percent))
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) ([]any, error) { return row.Values() })
	if err != nil {
		return nil, fmt.Errorf("choose rows of %s: %w", table, err)
	}
	return keys, nil
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

func quoteAll(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = quote(n)
	}
	return strings.Join(quoted, ", ")
}
