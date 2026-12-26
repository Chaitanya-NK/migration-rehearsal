// Package seed fills an empty schema with believable rows.
package seed

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// table is one table of the user's schema, as PostgreSQL describes it.
type table struct {
	oid     uint32
	name    pgx.Identifier // schema and name
	columns []*column
	uniques [][]*column
	foreign []foreignKey
}

type column struct {
	number    int16
	name      string
	typ       string // full type, such as "character varying(20)"
	base      string // short name without modifiers, such as "varchar"
	element   string // for arrays, the short name of the element
	enum      int64  // for enums, the number of labels
	modifier  int32
	notNull   bool
	defaulted bool
	generated bool
	sequence  string // the sequence behind a serial or identity column

	choices     string // SQL array of the values that a CHECK allows
	choiceCount int64
	min, max    *float64 // limits from a CHECK

	pick func(row string) string // set by the plan
}

type foreignKey struct {
	columns []*column
	parent  *table
	targets []*column
}

func (t *table) label() string {
	if t.name[0] == "public" {
		return t.name[1]
	}
	return t.name[0] + "." + t.name[1]
}

func (t *table) column(number int16) *column {
	for _, c := range t.columns {
		if c.number == number {
			return c
		}
	}
	return nil
}

func (t *table) pickColumns(numbers []int16) []*column {
	var out []*column
	for _, n := range numbers {
		if c := t.column(n); c != nil {
			out = append(out, c)
		}
	}
	return out
}

// psql commands that newer versions of pg_dump add. The server does not know them.
var psqlOnly = regexp.MustCompile(`(?m)^\\(un)?restrict .*$`)

// LoadSchema runs a dump made with pg_dump --schema-only --no-owner --no-privileges.
func LoadSchema(ctx context.Context, url, dump string) error {
	// A dump changes settings such as search_path, so it gets its own connection.
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("connect to load the schema: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.PgConn().Exec(ctx, psqlOnly.ReplaceAllString(dump, "")).ReadAll(); err != nil {
		return fmt.Errorf("load the schema: %w", err)
	}
	return nil
}

const columnsQuery = `
SELECT c.oid, n.nspname, c.relname, a.attnum, a.attname,
       format_type(a.atttypid, a.atttypmod),
       b.typname, coalesce(e.typname, ''),
       (SELECT count(*) FROM pg_enum WHERE enumtypid = coalesce(e.oid, b.oid)),
       CASE WHEN t.typtype = 'd' THEN t.typtypmod ELSE a.atttypmod END,
       a.attnotnull, a.atthasdef, a.attgenerated <> '',
       coalesce(pg_get_serial_sequence(c.oid::regclass::text, a.attname),
                substring(pg_get_expr(d.adbin, d.adrelid) FROM 'nextval\(''(.+)''::regclass\)'), '')
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
JOIN pg_type t ON t.oid = a.atttypid
JOIN pg_type b ON b.oid = CASE WHEN t.typtype = 'd' THEN t.typbasetype ELSE t.oid END
LEFT JOIN pg_type e ON e.oid = b.typelem AND b.typcategory = 'A'
LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
  AND NOT EXISTS (SELECT 1 FROM pg_depend x WHERE x.classid = 'pg_class'::regclass AND x.objid = c.oid AND x.deptype = 'e')
ORDER BY n.nspname, c.relname, a.attnum`

// An index on an expression, such as lower(email), names its columns in pg_depend.
const uniquesQuery = `
SELECT i.indrelid, ARRAY(
    SELECT k FROM unnest(i.indkey[0:i.indnkeyatts - 1]) k WHERE k > 0
    UNION
    SELECT d.refobjsubid::smallint FROM pg_depend d
    WHERE i.indexprs IS NOT NULL AND d.classid = 'pg_class'::regclass AND d.objid = i.indexrelid
      AND d.refobjid = i.indrelid AND d.refobjsubid > 0)
FROM pg_index i WHERE i.indisunique
ORDER BY i.indnkeyatts, i.indexrelid`

const foreignKeysQuery = `
SELECT conrelid, conkey, confrelid, confkey FROM pg_constraint
WHERE contype = 'f' AND conparentid = 0
ORDER BY cardinality(conkey) DESC, oid`

// Checks on a column, and checks on the domain that a column uses.
const checksQuery = `
SELECT conrelid, conkey[1], pg_get_constraintdef(oid) FROM pg_constraint
WHERE contype = 'c' AND conrelid <> 0 AND cardinality(conkey) = 1
UNION ALL
SELECT a.attrelid, a.attnum, pg_get_constraintdef(k.oid) FROM pg_constraint k
JOIN pg_attribute a ON a.atttypid = k.contypid
WHERE k.contype = 'c' AND k.contypid <> 0`

func readSchema(ctx context.Context, conn *pgx.Conn) ([]*table, error) {
	var tables []*table
	byOID := map[uint32]*table{}

	rows, _ := conn.Query(ctx, columnsQuery) // the error comes back from ForEachRow
	var oid uint32
	var schema, name string
	var c column
	_, err := pgx.ForEachRow(rows, []any{
		&oid, &schema, &name, &c.number, &c.name, &c.typ, &c.base, &c.element, &c.enum,
		&c.modifier, &c.notNull, &c.defaulted, &c.generated, &c.sequence,
	}, func() error {
		if byOID[oid] == nil {
			byOID[oid] = &table{oid: oid, name: pgx.Identifier{schema, name}}
			tables = append(tables, byOID[oid])
		}
		next := c
		byOID[oid].columns = append(byOID[oid].columns, &next)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the columns: %w", err)
	}

	var keys, parentKeys []int16
	var parent uint32
	rows, _ = conn.Query(ctx, uniquesQuery)
	_, err = pgx.ForEachRow(rows, []any{&oid, &keys}, func() error {
		if t := byOID[oid]; t != nil {
			t.uniques = append(t.uniques, t.pickColumns(keys))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the unique indexes: %w", err)
	}

	rows, _ = conn.Query(ctx, foreignKeysQuery)
	_, err = pgx.ForEachRow(rows, []any{&oid, &keys, &parent, &parentKeys}, func() error {
		if t, p := byOID[oid], byOID[parent]; t != nil && p != nil {
			t.foreign = append(t.foreign, foreignKey{t.pickColumns(keys), p, p.pickColumns(parentKeys)})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the foreign keys: %w", err)
	}

	var number int16
	var definition string
	rows, _ = conn.Query(ctx, checksQuery)
	_, err = pgx.ForEachRow(rows, []any{&oid, &number, &definition}, func() error {
		if t := byOID[oid]; t != nil {
			t.column(number).applyCheck(definition)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the checks: %w", err)
	}
	for _, t := range tables {
		for _, c := range t.columns {
			if c.choices == "" {
				continue
			}
			if err := conn.QueryRow(ctx, "SELECT cardinality("+c.choices+")").Scan(&c.choiceCount); err != nil {
				return nil, fmt.Errorf("read the allowed values of %s.%s: %w", t.label(), c.name, err)
			}
		}
	}
	return tables, nil
}

var (
	allowedValues = regexp.MustCompile(`= ANY \((.*)\)\)\)`)
	limit         = regexp.MustCompile(`(>=|>|<=|<) \(?'?(-?\d+(?:\.\d+)?)`)
)

// applyCheck understands the two common kinds of CHECK: a list of values, and
// limits on a number. Anything else is found out when a row is refused.
func (c *column) applyCheck(definition string) {
	if strings.Contains(definition, " OR ") {
		return
	}
	if m := allowedValues.FindStringSubmatch(definition); m != nil {
		c.choices = m[1]
		return
	}
	for _, m := range limit.FindAllStringSubmatch(definition, -1) {
		n, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			continue
		}
		step := c.step()
		switch m[1] {
		case ">":
			n += step
			c.min = &n
		case ">=":
			c.min = &n
		case "<":
			n -= step
			c.max = &n
		case "<=":
			c.max = &n
		}
	}
}
