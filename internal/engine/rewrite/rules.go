package rewrite

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	pg "github.com/sqlc-dev/oliphant"
	"google.golang.org/protobuf/proto"
)

var (
	createIndex = regexp.MustCompile(`(?i)^CREATE\s+(UNIQUE\s+)?INDEX\b`)
	dropIndex   = regexp.MustCompile(`(?i)^DROP\s+INDEX\b`)
	reindex     = regexp.MustCompile(`(?i)^REINDEX\s+(\([^)]*\)\s*)?(INDEX|TABLE|SCHEMA)\b`)
)

func (r *rewriter) index(s *pg.IndexStmt) []piece {
	table := label(s.Relation)
	switch {
	case s.Concurrent:
		return []piece{{sql: r.SQL, patience: endless}}
	case r.created[table]:
		return []piece{{sql: r.SQL}}
	case r.facts.Tables[table].Partitioned:
		r.advise("%s has partitions. Build the index on each partition with CREATE INDEX CONCURRENTLY first, and then on the parent.", table)
		return []piece{{sql: r.SQL, patience: brief}}
	case !createIndex.MatchString(r.SQL): // a comment stands between the words
		return []piece{{sql: r.SQL, patience: brief}}
	}
	r.change("Builds the index on %s with CONCURRENTLY, so writes go on. It takes longer. "+
		"If it fails, it leaves an invalid index behind: drop that before you try again.", table)
	return []piece{{
		sql: createIndex.ReplaceAllString(r.SQL, "$0 CONCURRENTLY"), why: "Writes go on while this builds.", patience: endless,
	}}
}

func (r *rewriter) drop(node *pg.Node, s *pg.DropStmt) []piece {
	switch s.RemoveType {
	case pg.ObjectType_OBJECT_TABLE, pg.ObjectType_OBJECT_VIEW:
		r.advise("Make sure that no running version of your application still uses what this drops.")
	case pg.ObjectType_OBJECT_INDEX:
		if s.Concurrent {
			return []piece{{sql: r.SQL, patience: endless}}
		}
		if s.Behavior == pg.DropBehavior_DROP_CASCADE || !dropIndex.MatchString(r.SQL) {
			break
		}
		r.change("Drops the index with CONCURRENTLY, so nobody waits.")
		s.Concurrent = true
		all := s.Objects
		var out []piece
		for _, one := range all { // CONCURRENTLY takes one index at a time
			s.Objects = []*pg.Node{one}
			out = append(out, piece{sql: deparse(node), patience: endless})
		}
		return out
	default:
	}
	return []piece{{sql: r.SQL, patience: brief}}
}

func (r *rewriter) reindex(s *pg.ReindexStmt) []piece {
	for _, p := range s.Params {
		if p.GetDefElem().GetDefname() == "concurrently" {
			return []piece{{sql: r.SQL, patience: endless}}
		}
	}
	if !reindex.MatchString(r.SQL) {
		return []piece{{sql: r.SQL}}
	}
	r.change("Rebuilds with CONCURRENTLY, so writes go on. It takes longer.")
	return []piece{{sql: reindex.ReplaceAllString(r.SQL, "$0 CONCURRENTLY"), patience: endless}}
}

func (r *rewriter) rename(s *pg.RenameStmt) {
	switch s.RenameType {
	case pg.ObjectType_OBJECT_COLUMN:
		r.advise("Nobody can switch the database and every server of your application at the same moment. Add the column %s next to %s and write to both, "+
			"copy the old values, move the reads, and drop %s in a later migration.", s.Newname, s.Subname, s.Subname)
	case pg.ObjectType_OBJECT_TABLE:
		r.advise("Nobody can switch the database and every server of your application at the same moment. "+
			"In the same transaction, create a view with the old name %s, and drop it once nobody uses it.", s.Relation.Relname)
	default:
	}
}

// alterTable looks at each part of an ALTER TABLE. If one of them needs another
// way, every part becomes a statement of its own.
func (r *rewriter) alterTable(s *pg.AlterTableStmt) []piece {
	before := len(r.changes)
	a := alter{rewriter: r, stmt: s, table: r.facts.Tables[label(s.Relation)]}
	var out []piece
	for _, node := range s.Cmds {
		if pieces := a.part(node.GetAlterTableCmd()); pieces != nil {
			out = append(out, pieces...)
		} else {
			out = append(out, piece{sql: a.sql(node), patience: brief})
		}
		// Changing the types of two columns is fine, but not after anything else.
		if node.GetAlterTableCmd().Subtype != pg.AlterTableType_AT_AlterColumnType {
			r.touched[a.name()] = true
		}
	}
	r.touched[a.name()] = true
	if len(r.changes) == before {
		return []piece{{sql: r.SQL, patience: brief}}
	}
	return out
}

type alter struct {
	*rewriter
	stmt  *pg.AlterTableStmt
	table Table
}

// sql writes an ALTER TABLE with a single part.
func (a *alter) sql(part *pg.Node) string {
	return deparse(&pg.Node{Node: &pg.Node_AlterTableStmt{AlterTableStmt: &pg.AlterTableStmt{
		Relation: a.stmt.Relation, Objtype: a.stmt.Objtype, MissingOk: a.stmt.MissingOk, Cmds: []*pg.Node{part},
	}}})
}

// do writes an ALTER TABLE from text.
func (a *alter) do(format string, args ...any) string {
	return "ALTER TABLE " + quoteTable(a.stmt.Relation) + " " + fmt.Sprintf(format, args...)
}

func (a *alter) name() string { return label(a.stmt.Relation) }

// part returns nil if the part is fine as it is.
func (a *alter) part(cmd *pg.AlterTableCmd) []piece {
	switch cmd.Subtype {
	case pg.AlterTableType_AT_SetNotNull:
		if a.table.NotNull[cmd.Name] {
			return nil
		}
		a.change("Checks that %s has no empty values without stopping anyone, and only then makes it NOT NULL.", cmd.Name)
		return a.notNull(cmd.Name)
	case pg.AlterTableType_AT_AddConstraint:
		return a.constraint(cmd.Def.GetConstraint())
	case pg.AlterTableType_AT_AddColumn:
		return a.addColumn(cmd)
	case pg.AlterTableType_AT_AlterColumnType:
		return a.changeType(cmd)
	case pg.AlterTableType_AT_DropConstraint:
		delete(a.facts.Names, cmd.Name) // the next statement may use it again
	case pg.AlterTableType_AT_DropColumn:
		a.advise("Make sure that no running version of your application still uses the column %s.", cmd.Name)
	default:
	}
	return nil
}

// notNull makes a column NOT NULL. PostgreSQL skips its own slow check if a valid
// constraint proves the same.
func (a *alter) notNull(column string) []piece {
	proof := quote(a.freshName(a.stmt.Relation.Relname, column, "has_value"))
	column = quote(column)
	return []piece{
		{
			sql: a.do("ADD CONSTRAINT %s CHECK (%s IS NOT NULL) NOT VALID", proof, column), patience: brief,
			why: "A constraint that is checked separately lets everyone go on.",
		},
		{sql: a.do("VALIDATE CONSTRAINT %s", proof)},
		{sql: a.do("ALTER COLUMN %s SET NOT NULL", column), patience: brief},
		{sql: a.do("DROP CONSTRAINT %s", proof), patience: brief},
	}
}

func (a *alter) constraint(c *pg.Constraint) []piece {
	table := a.stmt.Relation.Relname
	switch c.Contype {
	case pg.ConstrType_CONSTR_FOREIGN:
		if c.SkipValidation || !c.IsEnforced {
			return nil
		}
		if a.table.Partitioned {
			a.advise("%s has partitions. Add the foreign key to each partition first, with NOT VALID and then VALIDATE CONSTRAINT.", a.name())
			return nil
		}
		a.change("Adds the foreign key without checking the rows, and checks them in a second step that stops nobody.")
		return a.validateLater(c, table, strings.Join(names(c.FkAttrs), "_"), "fkey")
	case pg.ConstrType_CONSTR_CHECK:
		if c.SkipValidation || !c.IsEnforced {
			return nil
		}
		a.change("Adds the check without looking at the rows, and looks at them in a second step that stops nobody.")
		parts := []string{table}
		if columns := columnsIn(c.RawExpr); len(columns) == 1 {
			parts = append(parts, columns[0])
		}
		return a.validateLater(c, append(parts, "check")...)
	case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
		if c.Indexname != "" {
			return nil
		}
		if a.table.Partitioned || c.WithoutOverlaps {
			a.advise("The index for this constraint cannot be built with CONCURRENTLY. Run it when few people use %s.", a.name())
			return nil
		}
		return a.key(c)
	case pg.ConstrType_CONSTR_EXCLUSION:
		a.advise("PostgreSQL cannot add an EXCLUDE constraint without stopping writes. Run it when few people use %s.", a.name())
	default:
	}
	return nil
}

// validateLater adds a constraint for new rows only, and then checks the old ones.
func (a *alter) validateLater(c *pg.Constraint, name ...string) []piece {
	c = proto.CloneOf(c)
	if c.Conname == "" {
		c.Conname = a.freshName(name...)
	}
	c.SkipValidation, c.InitiallyValid = true, false
	return []piece{
		{sql: a.sql(addConstraint(c)), why: "This checks new rows only. The next statement checks the others, while everyone goes on.", patience: brief},
		{sql: a.do("VALIDATE CONSTRAINT %s", quote(c.Conname))},
	}
}

// key builds the index of a UNIQUE or PRIMARY KEY first, and then adopts it.
func (a *alter) key(c *pg.Constraint) []piece {
	table, columns := a.stmt.Relation.Relname, names(c.Keys)
	name := c.Conname
	switch {
	case name != "":
	case c.Contype == pg.ConstrType_CONSTR_PRIMARY:
		name = a.freshName(table, "pkey")
	default:
		name = a.freshName(append(append([]string{table}, columns...), "key")...)
	}
	a.change("Builds the index on %s with CONCURRENTLY first, so writes go on. The constraint then takes it over in a moment.", a.name())

	var out []piece
	if c.Contype == pg.ConstrType_CONSTR_PRIMARY {
		for _, column := range columns {
			if !a.table.NotNull[column] {
				out = append(out, a.notNull(column)...)
			}
		}
	}
	index := &pg.IndexStmt{
		Idxname: name, Relation: a.stmt.Relation, AccessMethod: "btree", Unique: true, Concurrent: true,
		NullsNotDistinct: c.NullsNotDistinct, Options: c.Options, TableSpace: c.Indexspace,
		IndexParams: indexColumns(columns), IndexIncludingParams: indexColumns(names(c.Including)),
	}
	adopt := &pg.Constraint{
		Contype: c.Contype, Conname: name, Indexname: name, Deferrable: c.Deferrable, Initdeferred: c.Initdeferred,
		IsEnforced: true, InitiallyValid: true,
	}
	return append(
		out,
		piece{sql: deparse(&pg.Node{Node: &pg.Node_IndexStmt{IndexStmt: index}}), why: "Writes go on while this builds.", patience: endless},
		piece{sql: a.sql(addConstraint(adopt)), patience: brief},
	)
}

func indexColumns(columns []string) []*pg.Node {
	var out []*pg.Node
	for _, column := range columns {
		out = append(out, &pg.Node{Node: &pg.Node_IndexElem{IndexElem: &pg.IndexElem{
			Name: column, Ordering: pg.SortByDir_SORTBY_DEFAULT, NullsOrdering: pg.SortByNulls_SORTBY_NULLS_DEFAULT,
		}}})
	}
	return out
}

func addConstraint(c *pg.Constraint) *pg.Node {
	return &pg.Node{Node: &pg.Node_AlterTableCmd{AlterTableCmd: &pg.AlterTableCmd{
		Subtype: pg.AlterTableType_AT_AddConstraint, Behavior: pg.DropBehavior_DROP_RESTRICT,
		Def: &pg.Node{Node: &pg.Node_Constraint{Constraint: c}},
	}}}
}

// addColumn takes the slow parts out of ADD COLUMN: an index, a check, and a
// default value that is different for every row.
func (a *alter) addColumn(cmd *pg.AlterTableCmd) []piece {
	column := cmd.Def.GetColumnDef()
	if kind := numbered(column); kind != "" {
		a.advise("%s gives every row its own value, so it copies the whole table. "+
			"Add a plain column, fill it in small groups, and then connect it to a sequence.", kind)
		return nil
	}
	var kept, moved []*pg.Constraint
	var value *pg.Node
	notNull := false
	for _, node := range column.Constraints {
		c := node.GetConstraint()
		switch c.Contype {
		case pg.ConstrType_CONSTR_GENERATED:
			if c.GeneratedKind != "v" {
				a.advise("A stored generated column copies the whole table. Add a plain column, keep it up to date with a trigger, and fill it in small groups.")
			}
			return nil
		case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY:
			c = proto.CloneOf(c)
			c.Keys = []*pg.Node{{Node: &pg.Node_String_{String_: &pg.String{Sval: column.Colname}}}}
			moved = append(moved, c)
		case pg.ConstrType_CONSTR_CHECK:
			moved = append(moved, c)
		case pg.ConstrType_CONSTR_DEFAULT:
			if a.differs(c.RawExpr) {
				value = c.RawExpr
			} else {
				kept = append(kept, c)
			}
		case pg.ConstrType_CONSTR_NOTNULL:
			notNull = true
			kept = append(kept, c)
		default:
			kept = append(kept, c)
		}
	}
	if value == nil && len(moved) == 0 {
		return nil
	}
	if value != nil && (len(a.table.Key) == 0 || a.table.Triggers || cmd.MissingOk) {
		a.advise("The default of %s is different for every row, so this copies the whole table. "+
			"Add the column without a default, set the default, and fill the old rows in small groups.", column.Colname)
		return nil
	}

	if value != nil && notNull {
		kept = slices.DeleteFunc(kept, func(c *pg.Constraint) bool { return c.Contype == pg.ConstrType_CONSTR_NOTNULL })
	}
	cmd = proto.CloneOf(cmd)
	plain := cmd.Def.GetColumnDef()
	plain.Constraints = nil
	for _, c := range kept {
		plain.Constraints = append(plain.Constraints, &pg.Node{Node: &pg.Node_Constraint{Constraint: c}})
	}
	out := []piece{{sql: a.sql(&pg.Node{Node: &pg.Node_AlterTableCmd{AlterTableCmd: cmd}}), patience: brief}}
	if value != nil {
		a.change("Adds %s empty and sets its default for new rows. Then it fills the old rows in groups of %d, instead of copying the whole table at once.",
			column.Colname, batch)
		name, text := quote(column.Colname), expression(value)
		out = append(
			out,
			piece{sql: a.do("ALTER COLUMN %s SET DEFAULT %s", name, text), patience: brief},
			inBatches(a.stmt.Relation, a.table.Key, fmt.Sprintf("UPDATE %s SET %s = %s WHERE %s IS NULL",
				quoteTable(a.stmt.Relation), name, text, name), "This fills the old rows, a few at a time."),
		)
		if notNull {
			out = append(out, a.notNull(column.Colname)...)
		}
	}
	for _, c := range moved {
		out = append(out, a.constraint(c)...)
	}
	return out
}

// numbered returns the kind of a column that counts by itself.
func numbered(c *pg.ColumnDef) string {
	if types := names(c.TypeName.GetNames()); len(types) == 1 && strings.Contains(types[0], "serial") {
		return types[0]
	}
	for _, node := range c.Constraints {
		if node.GetConstraint().Contype == pg.ConstrType_CONSTR_IDENTITY {
			return "GENERATED AS IDENTITY"
		}
	}
	return ""
}

// Functions that return something else for every row.
var volatile = []string{
	"gen_random_uuid", "uuidv4", "uuidv7", "uuid_generate_v1", "uuid_generate_v1mc", "uuid_generate_v4",
	"random", "random_normal", "gen_random_bytes", "clock_timestamp", "timeofday", "nextval",
}

// differs reports whether a default can be different for every row. Then
// PostgreSQL must write every row, instead of storing the value once.
func (a *alter) differs(value *pg.Node) bool {
	return isVolatile(value) || len(functionsIn(value)) > 0 && a.read(a.name()) >= batch
}

func isVolatile(value *pg.Node) bool {
	return slices.ContainsFunc(functionsIn(value), func(name string) bool { return slices.Contains(volatile, name) })
}

func functionsIn(value *pg.Node) []string {
	var out []string
	walk(value, func(m proto.Message) {
		if call, ok := m.(*pg.FuncCall); ok {
			path := names(call.Funcname)
			out = append(out, path[len(path)-1])
		}
	})
	return out
}

// columnsIn returns the columns that an expression uses.
func columnsIn(value *pg.Node) []string {
	var out []string
	walk(value, func(m proto.Message) {
		if ref, ok := m.(*pg.ColumnRef); ok {
			if path := names(ref.Fields); !slices.Contains(out, path[len(path)-1]) {
				out = append(out, path[len(path)-1])
			}
		}
	})
	return out
}

// expression writes a value as SQL.
func expression(value *pg.Node) string {
	return strings.TrimPrefix(deparse(&pg.Node{Node: &pg.Node_SelectStmt{SelectStmt: &pg.SelectStmt{
		TargetList:  []*pg.Node{{Node: &pg.Node_ResTarget{ResTarget: &pg.ResTarget{Val: value}}}},
		LimitOption: pg.LimitOption_LIMIT_OPTION_DEFAULT, Op: pg.SetOperation_SETOP_NONE,
	}}}), "SELECT ")
}
