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
	Triggers    bool // some run when a row changes
	Columns     map[string]Column
}

// Column is one column, with everything that depends on it.
type Column struct {
	NotNull bool
	Default string // as SQL
	Comment string
	Checks  []Part
	Indexes []Part // without those of constraints
	// Fixed says why another column cannot take its place. It is empty if one can.
	Fixed string
}

// Part is something with a name and a definition.
type Part struct{ Name, SQL string }

const factsQuery = `
SELECT CASE n.nspname WHEN 'public' THEN '' ELSE n.nspname || '.' END || c.relname, c.relkind = 'p',
       ARRAY(SELECT a.attname::text FROM pg_index i
             CROSS JOIN LATERAL unnest(i.indkey[0:i.indnkeyatts - 1]) WITH ORDINALITY AS k(number, position)
             JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.number
             WHERE i.indrelid = c.oid AND i.indisprimary ORDER BY k.position),
       ARRAY(SELECT attname::text FROM pg_attribute WHERE attrelid = c.oid AND attnum > 0 AND attnotnull AND NOT attisdropped),
       -- 16 is the bit for UPDATE
       EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid = c.oid AND NOT tgisinternal AND tgtype & 16 > 0)
FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'`

// uses lists the objects that depend on column a of table c.
const uses = `(SELECT DISTINCT classid, objid FROM pg_depend
             WHERE refclassid = 'pg_class'::regclass AND refobjid = c.oid AND refobjsubid = a.attnum) uses`

// pg_depend knows who uses a column. We can move checks and plain indexes to
// another column, but nothing else.
const columnsQuery = `
SELECT CASE n.nspname WHEN 'public' THEN '' ELSE n.nspname || '.' END || c.relname, a.attname::text, a.attnotnull,
       CASE WHEN a.attgenerated = '' THEN coalesce(pg_get_expr(def.adbin, def.adrelid), '') ELSE '' END,
       coalesce(col_description(c.oid, a.attnum), ''),
       ARRAY(SELECT conname::text FROM pg_constraint WHERE conrelid = c.oid AND contype = 'c' AND a.attnum = ANY (conkey) ORDER BY conname),
       ARRAY(SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = c.oid AND contype = 'c' AND a.attnum = ANY (conkey) ORDER BY conname),
       ARRAY(SELECT i.relname::text FROM ` + uses + ` JOIN pg_class i ON i.oid = uses.objid AND i.relkind = 'i' ORDER BY i.relname),
       ARRAY(SELECT pg_get_indexdef(i.oid) FROM ` + uses + ` JOIN pg_class i ON i.oid = uses.objid AND i.relkind = 'i' ORDER BY i.relname),
       CASE
           WHEN a.attidentity <> '' OR EXISTS (SELECT 1 FROM ` + uses + ` JOIN pg_class s ON s.oid = uses.objid AND s.relkind = 'S') THEN 'the column counts by itself'
           WHEN a.attgenerated <> '' THEN 'the column is generated'
           WHEN EXISTS (SELECT 1 FROM pg_constraint k WHERE k.contype IN ('p', 'u', 'x', 'f')
                        AND (k.conrelid = c.oid AND a.attnum = ANY (k.conkey) OR k.confrelid = c.oid AND a.attnum = ANY (k.confkey))) THEN 'the column is part of a key'
           WHEN EXISTS (SELECT 1 FROM ` + uses + ` WHERE uses.classid NOT IN ('pg_class'::regclass, 'pg_constraint'::regclass) AND uses.objid IS DISTINCT FROM def.oid)
               THEN 'a view, a trigger or another column uses it'
           WHEN a.attacl IS NOT NULL THEN 'the column has its own permissions'
           WHEN c.relkind = 'p' OR EXISTS (SELECT 1 FROM pg_inherits WHERE c.oid IN (inhrelid, inhparent)) THEN 'the table has partitions'
           ELSE ''
       END
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
LEFT JOIN pg_attrdef def ON def.adrelid = c.oid AND def.adnum = a.attnum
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
	var partitioned, triggers bool
	var key, notNull []string
	rows, _ := conn.Query(ctx, factsQuery) // the error comes back from ForEachRow
	_, err = pgx.ForEachRow(rows, []any{&name, &partitioned, &key, &notNull, &triggers}, func() error {
		facts.Tables[name] = Table{Key: append([]string{}, key...), NotNull: set(notNull), Partitioned: partitioned, Triggers: triggers, Columns: map[string]Column{}}
		return nil
	})
	if err != nil {
		return facts, fmt.Errorf("read the tables: %w", err)
	}
	if err := readColumns(ctx, conn, facts); err != nil {
		return facts, err
	}
	rows, _ = conn.Query(ctx, namesQuery)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return facts, fmt.Errorf("read the names of constraints: %w", err)
	}
	facts.Names = set(names)
	return facts, nil
}

func readColumns(ctx context.Context, conn *pgx.Conn, facts Facts) error {
	var table, name string
	var c Column
	var checks, checkSQL, indexes, indexSQL []string
	rows, _ := conn.Query(ctx, columnsQuery) // the error comes back from ForEachRow
	into := []any{&table, &name, &c.NotNull, &c.Default, &c.Comment, &checks, &checkSQL, &indexes, &indexSQL, &c.Fixed}
	_, err := pgx.ForEachRow(rows, into, func() error {
		c.Checks, c.Indexes = parts(checks, checkSQL), parts(indexes, indexSQL)
		facts.Tables[table].Columns[name] = c
		return nil
	})
	if err != nil {
		return fmt.Errorf("read the columns: %w", err)
	}
	return nil
}

func parts(names, sql []string) []Part {
	var out []Part
	for i := range names {
		out = append(out, Part{names[i], sql[i]})
	}
	return out
}

func set(names []string) map[string]bool {
	out := map[string]bool{}
	for _, name := range names {
		out[name] = true
	}
	return out
}
