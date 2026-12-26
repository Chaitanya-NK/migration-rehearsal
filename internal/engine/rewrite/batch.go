package rewrite

import (
	"fmt"
	"slices"
	"strings"

	pg "github.com/sqlc-dev/oliphant"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func (r *rewriter) update(s *pg.UpdateStmt) []piece {
	key := r.facts.Tables[label(s.Relation)].Key
	for _, target := range s.TargetList {
		if slices.Contains(key, target.GetResTarget().GetName()) {
			key = nil // rows would move while we walk through them
		}
	}
	return r.change1000(s.Relation, s, key, s.WhereClause == nil, s.WithClause != nil || s.ReturningClause != nil)
}

func (r *rewriter) delete(s *pg.DeleteStmt) []piece {
	key := r.facts.Tables[label(s.Relation)].Key
	return r.change1000(s.Relation, s, key, s.WhereClause == nil, s.WithClause != nil || s.ReturningClause != nil)
}

// change1000 splits a big UPDATE or DELETE into small transactions, so that each
// row stays locked only for a moment.
func (r *rewriter) change1000(table *pg.RangeVar, statement proto.Message, key []string, all, unusual bool) []piece {
	same := []piece{{sql: r.SQL}}
	name := label(table)
	if r.created[name] || (!all && r.changed(name) < batch) {
		return same
	}
	mentions := 0
	walk(statement, func(m proto.Message) {
		if other, ok := m.(*pg.RangeVar); ok && label(other) == name {
			mentions++
		}
	})
	if len(key) == 0 || unusual || mentions > 1 {
		r.advise("Change the rows of %s in small groups, each in its own transaction. This statement is too unusual to do it automatically.", name)
		return same
	}
	r.change("Changes %s in groups of %d rows. Each row is locked for a moment, not until the end. "+
		"New rows can arrive in between, so your application must already write them the new way.", name, batch)
	return []piece{inBatches(table, key, r.SQL, "This changes a few rows at a time, so nobody waits for long.")}
}

// inBatches walks through a table in the order of its primary key.
func inBatches(table *pg.RangeVar, key []string, sql, why string) piece {
	alias := table.GetAlias().GetAliasname()
	if alias == "" {
		alias = table.Relname
	}
	of := func(owner string) string {
		out := make([]string, len(key))
		for i, column := range key {
			out[i] = owner + "." + quote(column)
		}
		if len(out) == 1 {
			return out[0]
		}
		return "(" + strings.Join(out, ", ") + ")"
	}
	columns := quoteAll(key)
	bare := columns
	if len(key) > 1 {
		bare = "(" + columns + ")"
	}
	backwards := strings.ReplaceAll(columns, ", ", " DESC, ") + " DESC"
	condition := fmt.Sprintf("%s >= %s AND %s <= %s", of(quote(alias)), of("batch_start"), of(quote(alias)), of("batch_end"))
	tag := "$$"
	if strings.Contains(sql, tag) {
		tag = "$batches$"
	}
	body := `DO ` + tag + `
DECLARE
  batch_start record;
  batch_end record;
BEGIN
  SELECT {columns} INTO batch_start FROM {table} ORDER BY {columns} LIMIT 1;
  WHILE FOUND LOOP
    SELECT {columns} INTO batch_end
    FROM (SELECT {columns} FROM {table} WHERE {bare} >= {start} ORDER BY {columns} LIMIT {batch}) AS batch
    ORDER BY {backwards} LIMIT 1;

    {statement};
    COMMIT;

    SELECT {columns} INTO batch_start FROM {table} WHERE {bare} > {end} ORDER BY {columns} LIMIT 1;
  END LOOP;
END ` + tag
	body = strings.NewReplacer(
		"{columns}", columns, "{table}", quoteTable(table), "{bare}", bare, "{start}", of("batch_start"), "{end}", of("batch_end"),
		"{backwards}", backwards, "{batch}", fmt.Sprint(batch), "{statement}", where(sql, condition),
	).Replace(body)
	return piece{sql: body, why: why, patience: endless}
}

// walk visits every node below a message.
func walk(m proto.Message, visit func(proto.Message)) {
	visit(m)
	m.ProtoReflect().Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.Kind() != protoreflect.MessageKind:
		case field.IsList():
			for i := range value.List().Len() {
				walk(value.List().Get(i).Message().Interface(), visit)
			}
		default:
			walk(value.Message().Interface(), visit)
		}
		return true
	})
}
