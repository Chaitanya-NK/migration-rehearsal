// Package rewrite turns a migration that blocks people into one that does not.
//
// Every rule uses a way that the PostgreSQL manual describes. The rules only
// suggest: the new version must be rehearsed too, on the same data.
package rewrite

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	pg "github.com/sqlc-dev/oliphant"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
)

// Plan is a safer version of a migration.
type Plan struct {
	SQL     string // the whole new file; empty if there is nothing to change
	Changes []Note
	Advice  []Note // problems that only a person can solve
}

// Note is about one statement of the original.
type Note struct {
	Line int // in the original file; 0 if it is about the whole migration
	Text string
}

// Safer looks for a safer way to do the same. The steps say what each statement
// did in the rehearsal. The new version must not run in one transaction.
//
// With a wait above zero, a statement that would stop others waits only that long
// for its lock. Then it lets them go on, and tries again.
func Safer(file string, steps []runner.Step, facts Facts, wait time.Duration) (Plan, error) {
	statements, err := runner.Split(file)
	if err != nil {
		return Plan{}, fmt.Errorf("read the migration: %w", err)
	}
	r := &rewriter{facts: facts, created: map[string]bool{}, touched: map[string]bool{}}
	pieces := make([][]piece, len(statements))
	did := workOf(steps)
	for i, s := range statements {
		tree, err := pg.Parse(s.SQL)
		if err != nil {
			return Plan{}, fmt.Errorf("line %d: %w", s.Line, err)
		}
		if len(tree.Stmts) != 1 {
			return Plan{}, fmt.Errorf("line %d: expected one statement", s.Line)
		}
		r.current = current{Statement: s}
		if r.work = nil; i < len(did) {
			r.work = did[i]
		}
		if pieces[i] = r.statement(tree.Stmts[0].Stmt); r.undo {
			r.advise("This migration rolls back a part of itself, so it cannot be split into steps.")
			return Plan{Advice: r.advice}, nil
		}
	}
	if wait > 0 && slices.ContainsFunc(slices.Concat(pieces...), piece.canRetry) {
		r.changes = append(r.changes, Note{Text: fmt.Sprintf("Waits at most %d ms for a lock that stops others. If a slow query is in the way, it lets them go on, "+
			"and tries again a second later, for up to %d minutes.", wait.Milliseconds(), attempts/60)})
	}
	plan := Plan{Changes: r.changes, Advice: r.advice}
	if len(r.changes) == 0 {
		return plan, nil
	}
	if len(slices.Concat(pieces...)) > 1 {
		plan.Changes = append(plan.Changes, Note{Text: "Each statement is saved on its own, not in one transaction. " +
			"If one of them fails, the ones before it stay, so continue from there."})
	}
	plan.SQL = write(file, statements, pieces, wait)
	return plan, nil
}

// workOf returns the work of each statement in the file. BEGIN and COMMIT have no
// line if we added them ourselves.
func workOf(steps []runner.Step) [][]runner.Work {
	var out [][]runner.Work
	for _, s := range steps {
		if s.Line > 0 {
			out = append(out, s.Work)
		}
	}
	return out
}

// piece is one statement of the new version.
type piece struct {
	sql string
	why string // a comment above it
	// How long it may wait for a lock.
	patience patience
}

type patience int // zero leaves the lock timeout as it is

const (
	// brief is for a lock that stops others. They queue behind it, so it must
	// give up soon.
	brief patience = iota + 1
	// endless is for work that stops nobody. Giving up would only waste it.
	endless
)

type current struct {
	runner.Statement
	work []runner.Work
}

type rewriter struct {
	current
	facts   Facts
	created map[string]bool // tables that this migration creates; nobody uses them yet
	touched map[string]bool // tables that it has changed, so the facts may be out of date
	changes []Note
	advice  []Note
	undo    bool
}

func (r *rewriter) change(format string, args ...any) {
	r.changes = append(r.changes, Note{r.Line, fmt.Sprintf(format, args...)})
}

func (r *rewriter) advise(format string, args ...any) {
	r.advice = append(r.advice, Note{r.Line, fmt.Sprintf(format, args...)})
}

// statement returns what to run instead of one statement.
func (r *rewriter) statement(node *pg.Node) []piece {
	same := []piece{{sql: r.SQL}}
	sameBriefly := []piece{{sql: r.SQL, patience: brief}}
	switch s := node.Node.(type) {
	case *pg.Node_TransactionStmt:
		return r.transaction(s.TransactionStmt)
	case *pg.Node_LockStmt:
		return nil // it needs a transaction, and the new version has none
	case *pg.Node_VariableSetStmt:
		if s.VariableSetStmt.IsLocal { // it would last until the end of the statement
			return []piece{{sql: setLocal.ReplaceAllString(r.SQL, "SET ")}}
		}
	case *pg.Node_CreateStmt:
		r.created[label(s.CreateStmt.Relation)] = true
		return sameBriefly // a foreign key locks the other table
	case *pg.Node_CreateTableAsStmt:
		r.created[label(s.CreateTableAsStmt.Into.Rel)] = true
	case *pg.Node_IndexStmt:
		r.touched[label(s.IndexStmt.Relation)] = true
		return r.index(s.IndexStmt)
	case *pg.Node_DropStmt:
		return r.drop(node, s.DropStmt)
	case *pg.Node_ReindexStmt:
		return r.reindex(s.ReindexStmt)
	case *pg.Node_AlterTableStmt:
		if s.AlterTableStmt.Objtype == pg.ObjectType_OBJECT_TABLE && !r.created[label(s.AlterTableStmt.Relation)] {
			return r.alterTable(s.AlterTableStmt)
		}
		return sameBriefly
	case *pg.Node_RenameStmt:
		if s.RenameStmt.Relation != nil && !r.created[label(s.RenameStmt.Relation)] {
			r.touched[label(s.RenameStmt.Relation)] = true
			r.rename(s.RenameStmt)
		}
		return sameBriefly
	case *pg.Node_CreateTrigStmt:
		r.touched[label(s.CreateTrigStmt.Relation)] = true
		return sameBriefly
	case *pg.Node_UpdateStmt:
		return r.update(s.UpdateStmt)
	case *pg.Node_DeleteStmt:
		return r.delete(s.DeleteStmt)
	case *pg.Node_RefreshMatViewStmt:
		if !s.RefreshMatViewStmt.Concurrent {
			r.advise("REFRESH MATERIALIZED VIEW CONCURRENTLY lets people read meanwhile. It needs a unique index on the view.")
		}
	case *pg.Node_ClusterStmt:
		r.advise("CLUSTER stops everyone while it copies the table. The extension pg_repack does the same without that.")
	case *pg.Node_VacuumStmt:
		for _, o := range s.VacuumStmt.Options {
			if o.GetDefElem().GetDefname() == "full" {
				r.advise("VACUUM FULL stops everyone while it copies the table. The extension pg_repack does the same without that.")
			}
		}
	}
	return same
}

func (r *rewriter) transaction(s *pg.TransactionStmt) []piece {
	switch s.Kind {
	case pg.TransactionStmtKind_TRANS_STMT_BEGIN, pg.TransactionStmtKind_TRANS_STMT_START, pg.TransactionStmtKind_TRANS_STMT_COMMIT:
	default:
		r.undo = true
	}
	return nil
}

var setLocal = regexp.MustCompile(`(?i)^SET\s+LOCAL\s+`)

const batch = 1000 // rows to change at a time

// changed returns how many rows of a table the statement changed.
func (r *rewriter) changed(table string) int64 {
	for _, w := range r.work {
		if w.Table == table {
			return w.Changed
		}
	}
	return 0
}

// read returns how many rows of a table the statement read.
func (r *rewriter) read(table string) int64 {
	for _, w := range r.work {
		if w.Table == table {
			return w.Read
		}
	}
	return 0
}

// freshName returns a name that is not in use yet, as PostgreSQL would.
func (r *rewriter) freshName(parts ...string) string {
	base := strings.Join(parts, "_")
	for i := 0; ; i++ {
		suffix := ""
		if i > 0 {
			suffix = fmt.Sprint(i)
		}
		name := shorten(base, 63-len(suffix)) + suffix
		if !r.facts.Names[name] {
			if r.facts.Names == nil {
				r.facts.Names = map[string]bool{}
			}
			r.facts.Names[name] = true
			return name
		}
	}
}

// shorten cuts a name to a number of bytes, but never inside a letter.
func shorten(name string, size int) string {
	if len(name) <= size {
		return name
	}
	return strings.ToValidUTF8(name[:size], "")
}

// label is the name that people know a table by. It matches the names in Facts
// and in runner.Work.
func label(t *pg.RangeVar) string {
	if t.Schemaname == "" || t.Schemaname == "public" {
		return t.Relname
	}
	return t.Schemaname + "." + t.Relname
}

func names(nodes []*pg.Node) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, n.GetString_().GetSval())
	}
	return out
}

func deparse(node *pg.Node) string {
	sql, err := pg.Deparse(&pg.ParseResult{Stmts: []*pg.RawStmt{{Stmt: node}}})
	if err != nil {
		// Every tree comes from the parser, with small changes that the tests cover.
		panic(fmt.Sprintf("write SQL: %v", err))
	}
	return sql
}

// quote writes a name as SQL.
func quote(name string) string {
	scan, err := pg.Scan(name)
	plain := err == nil && len(scan.Tokens) == 1 && int(scan.Tokens[0].End) == len(name) && strings.ToLower(name) == name
	if plain && (scan.Tokens[0].Token == pg.Token_IDENT || scan.Tokens[0].KeywordKind == pg.KeywordKind_UNRESERVED_KEYWORD) && name[0] != '"' {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func quoteTable(t *pg.RangeVar) string {
	if t.Schemaname == "" {
		return quote(t.Relname)
	}
	return quote(t.Schemaname) + "." + quote(t.Relname)
}

func quoteAll(names []string) string {
	out := slices.Clone(names)
	for i := range out {
		out[i] = quote(out[i])
	}
	return strings.Join(out, ", ")
}
