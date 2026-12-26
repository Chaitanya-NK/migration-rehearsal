package rewrite

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	pg "github.com/sqlc-dev/oliphant"
	"github.com/sqlc-dev/oliphant/parser"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
)

// Hint is something that we can tell without a database.
type Hint struct {
	Note
	Mistake bool // PostgreSQL would refuse this
}

// Hints looks at a migration while somebody writes it. It does not know the
// tables, so it can only say what may happen.
func Hints(file string, oneTransaction bool) []Hint {
	if strings.TrimSpace(file) == "" {
		return nil
	}
	statements, err := runner.Split(file)
	if err != nil {
		line, text := 0, err.Error()
		if _, scanErr := fmt.Sscanf(text, "line %d:", &line); scanErr == nil {
			_, text, _ = strings.Cut(text, ": ")
		}
		return []Hint{{Note{line, sentence(text)}, true}}
	}
	h := hinter{created: map[string]bool{}, inTransaction: oneTransaction}
	for _, s := range statements {
		h.line = s.Line
		tree, err := pg.Parse(s.SQL)
		if err != nil {
			h.mistake(s, err)
			continue
		}
		h.statement(tree.Stmts[0].Stmt)
	}
	return h.hints
}

type hinter struct {
	line          int
	inTransaction bool
	created       map[string]bool
	hints         []Hint
}

func (h *hinter) warn(format string, args ...any) {
	h.hints = append(h.hints, Hint{Note: Note{h.line, fmt.Sprintf(format, args...)}})
}

func (h *hinter) mistake(s runner.Statement, err error) {
	text := err.Error()
	line := s.Line
	var bad *parser.Error
	if errors.As(err, &bad) {
		text = bad.Message
		if letters := []rune(s.SQL); bad.Cursorpos > 0 && bad.Cursorpos <= len(letters) {
			line += strings.Count(string(letters[:bad.Cursorpos-1]), "\n")
		}
	}
	h.hints = append(h.hints, Hint{Note{line, sentence(text)}, true})
}

func sentence(text string) string { return strings.ToUpper(text[:1]) + text[1:] + "." }

// alone is for statements that refuse to run in a transaction.
func (h *hinter) alone(what string) {
	if h.inTransaction {
		h.hints = append(h.hints, Hint{Note{h.line, what + " cannot run in a transaction."}, true})
	}
}

func (h *hinter) statement(node *pg.Node) {
	switch s := node.Node.(type) {
	case *pg.Node_TransactionStmt:
		switch s.TransactionStmt.Kind {
		case pg.TransactionStmtKind_TRANS_STMT_BEGIN, pg.TransactionStmtKind_TRANS_STMT_START:
			h.inTransaction = true
		case pg.TransactionStmtKind_TRANS_STMT_COMMIT, pg.TransactionStmtKind_TRANS_STMT_ROLLBACK:
			h.inTransaction = false
		default:
		}
	case *pg.Node_CreateStmt:
		h.created[label(s.CreateStmt.Relation)] = true
	case *pg.Node_CreateTableAsStmt:
		h.created[label(s.CreateTableAsStmt.Into.Rel)] = true
	case *pg.Node_IndexStmt:
		table := label(s.IndexStmt.Relation)
		if s.IndexStmt.Concurrent {
			h.alone("CREATE INDEX CONCURRENTLY")
		} else if !h.created[table] {
			h.warn("CREATE INDEX stops writes to %s until the index is ready.", table)
		}
	case *pg.Node_DropStmt:
		h.drop(s.DropStmt)
	case *pg.Node_ReindexStmt:
		concurrent := slices.ContainsFunc(s.ReindexStmt.Params, func(p *pg.Node) bool { return p.GetDefElem().GetDefname() == "concurrently" })
		if concurrent {
			h.alone("REINDEX CONCURRENTLY")
		} else {
			h.warn("REINDEX stops writes until the index is ready.")
		}
	case *pg.Node_AlterTableStmt:
		table := label(s.AlterTableStmt.Relation)
		if s.AlterTableStmt.Objtype == pg.ObjectType_OBJECT_TABLE && !h.created[table] {
			for _, part := range s.AlterTableStmt.Cmds {
				h.alterTable(table, part.GetAlterTableCmd())
			}
		}
	case *pg.Node_RenameStmt:
		if t := s.RenameStmt.Relation; t != nil && !h.created[label(t)] {
			switch s.RenameStmt.RenameType {
			case pg.ObjectType_OBJECT_COLUMN:
				h.warn("Requests that still use the name %s will fail.", s.RenameStmt.Subname)
			case pg.ObjectType_OBJECT_TABLE:
				h.warn("Requests that still use the name %s will fail.", label(t))
			default:
			}
		}
	case *pg.Node_UpdateStmt:
		h.changeAll("UPDATE", label(s.UpdateStmt.Relation), s.UpdateStmt.WhereClause)
	case *pg.Node_DeleteStmt:
		h.changeAll("DELETE", label(s.DeleteStmt.Relation), s.DeleteStmt.WhereClause)
	case *pg.Node_TruncateStmt:
		h.warn("TRUNCATE deletes every row, and stops reads and writes for a moment.")
	case *pg.Node_RefreshMatViewStmt:
		if !s.RefreshMatViewStmt.Concurrent {
			h.warn("REFRESH MATERIALIZED VIEW stops reads until it is ready.")
		}
	case *pg.Node_ClusterStmt:
		if s.ClusterStmt.Relation == nil {
			h.alone("CLUSTER without a table")
		}
		h.warn("CLUSTER stops reads and writes while it copies the table.")
	case *pg.Node_VacuumStmt:
		if !s.VacuumStmt.IsVacuumcmd {
			return // ANALYZE
		}
		h.alone("VACUUM")
		if slices.ContainsFunc(s.VacuumStmt.Options, func(o *pg.Node) bool { return o.GetDefElem().GetDefname() == "full" }) {
			h.warn("VACUUM FULL stops reads and writes while it copies the table.")
		}
	}
}

func (h *hinter) changeAll(what, table string, where *pg.Node) {
	if where == nil && !h.created[table] {
		h.warn("%s without WHERE changes every row of %s. Nobody else can change those rows until it is done.", what, table)
	}
}

func (h *hinter) drop(s *pg.DropStmt) {
	switch s.RemoveType {
	case pg.ObjectType_OBJECT_INDEX:
		if s.Concurrent {
			h.alone("DROP INDEX CONCURRENTLY")
		}
	case pg.ObjectType_OBJECT_TABLE, pg.ObjectType_OBJECT_VIEW:
		h.warn("Requests that still use what this drops will fail. A dropped table is gone for good.")
	default:
	}
}

func (h *hinter) alterTable(table string, cmd *pg.AlterTableCmd) {
	const everyone = "This stops reads and writes on %s while "
	switch cmd.Subtype {
	case pg.AlterTableType_AT_SetNotNull:
		h.warn(everyone+"PostgreSQL looks for empty values in %s.", table, cmd.Name)
	case pg.AlterTableType_AT_AlterColumnType:
		h.warn(everyone+"PostgreSQL copies the whole table, unless both types of %s are stored in the same way.", table, cmd.Name)
	case pg.AlterTableType_AT_DropColumn:
		h.warn("Requests that still use the column %s will fail.", cmd.Name)
	case pg.AlterTableType_AT_AddConstraint:
		c := cmd.Def.GetConstraint()
		switch c.Contype {
		case pg.ConstrType_CONSTR_FOREIGN:
			if !c.SkipValidation {
				h.warn("This stops writes to %s and %s while PostgreSQL checks every row.", table, label(c.Pktable))
			}
		case pg.ConstrType_CONSTR_CHECK:
			if !c.SkipValidation {
				h.warn(everyone+"PostgreSQL checks every row.", table)
			}
		case pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_EXCLUSION:
			if c.Indexname == "" {
				h.warn(everyone+"PostgreSQL builds an index.", table)
			}
		default:
		}
	case pg.AlterTableType_AT_AddColumn:
		h.addColumn(table, cmd.Def.GetColumnDef())
	default:
	}
}

func (h *hinter) addColumn(table string, column *pg.ColumnDef) {
	copies := numbered(column) != ""
	notNull, value := false, false
	for _, node := range column.Constraints {
		c := node.GetConstraint()
		switch c.Contype {
		case pg.ConstrType_CONSTR_NOTNULL, pg.ConstrType_CONSTR_PRIMARY:
			notNull = true
		case pg.ConstrType_CONSTR_GENERATED:
			value = true
			copies = copies || c.GeneratedKind != "v"
		case pg.ConstrType_CONSTR_DEFAULT:
			value = true
			copies = copies || isVolatile(c.RawExpr)
		default:
		}
	}
	switch {
	case copies:
		h.warn("Every row gets its own value for %s, so PostgreSQL copies the whole table. Meanwhile, nobody can use %s.", column.Colname, table)
	case notNull && !value:
		h.warn("This fails if %s has any rows, because %s would be empty in them. It needs a DEFAULT.", table, column.Colname)
	}
}
