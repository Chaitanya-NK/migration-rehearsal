package rewrite

import (
	"fmt"
	"strings"

	pg "github.com/sqlc-dev/oliphant"
	"google.golang.org/protobuf/proto"
)

// changeType gives a column another type. PostgreSQL would copy the whole table
// while nobody can use it. Instead, a new column gets the same values, a trigger
// keeps it up to date, and then the two change places.
func (a *alter) changeType(cmd *pg.AlterTableCmd) []piece {
	if a.read(a.name()) == 0 {
		return nil // these types are stored in the same way, so this is quick
	}
	column, known := a.table.Columns[cmd.Name]
	reason := column.Fixed
	switch {
	case !known || a.touched[a.name()]:
		reason = "an earlier statement changes this table too"
	case reason != "":
	case len(a.table.Key) == 0:
		reason = "the table has no primary key"
	case a.table.Triggers:
		reason = "the triggers of the table would run for every row"
	}
	if reason != "" {
		a.advise("Changing the type of %s copies the whole table. We cannot write a safer version, because %s. Add a new column with the new type yourself, "+
			"write to both, copy the old values in small groups, and then switch.", cmd.Name, reason)
		return nil
	}
	a.change("Fills a new column next to %s in groups of %d rows, while a trigger keeps it up to date. Then the new column takes the place of the old one in a moment. "+
		"It becomes the last column of the table, and the table needs more space until PostgreSQL has cleaned up.", cmd.Name, batch)

	table := a.stmt.Relation
	fresh := a.freshColumn(cmd.Name)
	oldName, newName := quote(cmd.Name), quote(fresh)
	def := cmd.Def.GetColumnDef()
	value, inTrigger := oldName, "NEW."+oldName
	if def.RawDefault != nil { // USING
		value = expression(def.RawDefault)
		inTrigger = expression(replaceColumns(def.RawDefault, func(name string) []string { return []string{"new", name} }))
	}
	sync := a.freshName(table.Relname, cmd.Name, "sync")
	function := quoteTable(&pg.RangeVar{Schemaname: table.Schemaname, Relname: sync})

	add := &pg.Node{Node: &pg.Node_AlterTableCmd{AlterTableCmd: &pg.AlterTableCmd{
		Subtype: pg.AlterTableType_AT_AddColumn, Behavior: pg.DropBehavior_DROP_RESTRICT,
		Def: &pg.Node{Node: &pg.Node_ColumnDef{ColumnDef: &pg.ColumnDef{
			Colname: fresh, TypeName: def.TypeName, CollClause: def.CollClause, IsLocal: true,
		}}},
	}}}
	out := []piece{
		{sql: a.sql(add), why: "A trigger writes to the new column too, from now on.", patience: brief},
		{sql: fmt.Sprintf("CREATE FUNCTION %s() RETURNS trigger LANGUAGE plpgsql AS $$\nBEGIN\n  NEW.%s := %s;\n  RETURN NEW;\nEND $$", function, newName, inTrigger)},
		{sql: fmt.Sprintf("CREATE TRIGGER %s BEFORE INSERT OR UPDATE ON %s\n  FOR EACH ROW EXECUTE FUNCTION %s()", quote(sync), quoteTable(table), function), patience: brief},
		inBatches(table, a.table.Key, fmt.Sprintf("UPDATE %s SET %s = %s", quoteTable(table), newName, value), "This fills the new column, a few rows at a time."),
	}

	// Everything that belongs to the old column, under other names for now.
	var renames []piece
	toNew := func(name string) []string { return []string{fresh} }
	for _, check := range column.Checks {
		c := parseOne("ALTER TABLE t ADD " + check.SQL).GetAlterTableStmt().Cmds[0].GetAlterTableCmd().Def.GetConstraint()
		c.RawExpr = replaceOnly(c.RawExpr, cmd.Name, toNew)
		c.Conname = a.freshName(check.Name, "new")
		out = append(out, a.validateLater(c)...)
		renames = append(renames, piece{sql: a.do("RENAME CONSTRAINT %s TO %s", quote(c.Conname), quote(check.Name))})
	}
	for _, index := range column.Indexes {
		tree := parseOne(index.SQL)
		s := tree.GetIndexStmt()
		s.Idxname, s.Concurrent = a.freshName(index.Name, "new"), true
		moveIndex(s, cmd.Name, fresh)
		out = append(out, piece{sql: deparse(tree), why: "Writes go on while this builds.", patience: endless})
		renames = append(renames, piece{sql: fmt.Sprintf("ALTER INDEX %s RENAME TO %s",
			quoteTable(&pg.RangeVar{Schemaname: table.Schemaname, Relname: s.Idxname}), quote(index.Name))})
	}
	if column.NotNull {
		out = append(out, a.notNull(fresh)...)
	}

	out = append(
		out,
		piece{sql: "BEGIN", why: "The two columns change places. Everyone sees either the old one or the new one.", patience: brief},
		piece{sql: fmt.Sprintf("DROP TRIGGER %s ON %s", quote(sync), quoteTable(table))},
		piece{sql: a.do("DROP COLUMN %s", oldName)},
		piece{sql: a.do("RENAME COLUMN %s TO %s", newName, oldName)},
	)
	if column.Default != "" {
		out = append(out, piece{sql: a.do("ALTER COLUMN %s SET DEFAULT %s", oldName, column.Default)})
	}
	if column.Comment != "" {
		out = append(out, piece{sql: fmt.Sprintf("COMMENT ON COLUMN %s.%s IS '%s'", quoteTable(table), oldName, strings.ReplaceAll(column.Comment, "'", "''"))})
	}
	out = append(out, renames...)
	return append(out, piece{sql: "COMMIT"}, piece{sql: "DROP FUNCTION " + function + "()"})
}

func (a *alter) freshColumn(name string) string {
	for i := 0; ; i++ {
		suffix := "_new"
		if i > 0 {
			suffix += fmt.Sprint(i)
		}
		fresh := shorten(name, 63-len(suffix)) + suffix
		if _, taken := a.table.Columns[fresh]; !taken {
			return fresh
		}
	}
}

// parseOne reads SQL that PostgreSQL itself has written.
func parseOne(sql string) *pg.Node {
	tree, err := pg.Parse(sql)
	if err != nil {
		panic(fmt.Sprintf("read %q: %v", sql, err))
	}
	return tree.Stmts[0].Stmt
}

// replaceColumns returns a copy of an expression in which every column has the
// path that the function returns.
func replaceColumns(value *pg.Node, path func(name string) []string) *pg.Node {
	value = proto.CloneOf(value)
	walk(value, func(m proto.Message) {
		if ref, ok := m.(*pg.ColumnRef); ok {
			old := names(ref.Fields)
			ref.Fields = nil
			for _, part := range path(old[len(old)-1]) {
				ref.Fields = append(ref.Fields, &pg.Node{Node: &pg.Node_String_{String_: &pg.String{Sval: part}}})
			}
		}
	})
	return value
}

// replaceOnly does the same for a single column.
func replaceOnly(value *pg.Node, column string, path func(string) []string) *pg.Node {
	return replaceColumns(value, func(name string) []string {
		if name == column {
			return path(name)
		}
		return []string{name}
	})
}

func moveIndex(s *pg.IndexStmt, from, to string) {
	path := func(string) []string { return []string{to} }
	for _, list := range [][]*pg.Node{s.IndexParams, s.IndexIncludingParams} {
		for _, node := range list {
			e := node.GetIndexElem()
			if e.Name == from {
				e.Name = to
			}
			if e.Expr != nil {
				e.Expr = replaceOnly(e.Expr, from, path)
			}
		}
	}
	if s.WhereClause != nil {
		s.WhereClause = replaceOnly(s.WhereClause, from, path)
	}
}
