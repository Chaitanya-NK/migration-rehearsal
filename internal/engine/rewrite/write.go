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

// Tools that keep the way back in the same file run each migration in a
// transaction, unless the file asks them not to.
var (
	gooseUp    = regexp.MustCompile(`(?mi)^--\s*\+goose\s+up\b.*$`)
	migrateUp  = regexp.MustCompile(`(?mi)^(--\s*\+migrate\s+up)\s*$`)
	dbmateUp   = regexp.MustCompile(`(?mi)^(--\s*migrate:up)\s*$`)
	gooseAlone = regexp.MustCompile(`(?mi)^--\s*\+goose\s+no\s+transaction\b`)
	setTimeout = regexp.MustCompile(`(?i)^SET\s+(SESSION\s+)?lock_timeout\b`)
	marker     = regexp.MustCompile(`(?mi)^--\s*\+(goose|migrate)\s+Statement(Begin|End)\s*$\n?`)
)

// write puts the new file together. It keeps the comments of the original.
func write(file string, statements []runner.Statement, pieces [][]piece, wait time.Duration) string {
	w := writer{timeout: noTimeout, own: "SET lock_timeout = '2s'"}
	if m := regexp.MustCompile(`(?mi)^--\s*\+(goose|migrate)\s+up\b`).FindStringSubmatch(file); m != nil {
		w.tool = strings.ToLower(m[1])
	}
	end := 0
	for i, s := range statements {
		start := find(file, end, s)
		w.comments(file[end:start])
		end = start + len(s.SQL)
		if end < len(file) && file[end] == ';' {
			end++
		}
		for len(pieces[i]) > 0 {
			n := 1
			if wait > 0 && pieces[i][0].canRetry() {
				if pieces[i][0].sql == "BEGIN" { // all of it is one attempt
					n = 1 + slices.IndexFunc(pieces[i], func(p piece) bool { return p.sql == "COMMIT" })
				}
				w.piece(retry(pieces[i][:n], wait))
			} else {
				p := pieces[i][0]
				if wait > 0 && newTable.MatchString(p.sql) {
					p.patience = 0 // it stops nobody
				}
				w.piece(p)
			}
			pieces[i] = pieces[i][n:]
		}
	}
	w.comments(file[end:])
	out := strings.TrimSpace(w.b.String()) + "\n"

	if !gooseAlone.MatchString(out) {
		out = gooseUp.ReplaceAllString(out, "-- +goose NO TRANSACTION\n$0")
	}
	out = migrateUp.ReplaceAllString(out, "$1 notransaction")
	return dbmateUp.ReplaceAllString(out, "$1 transaction:false")
}

const attempts = 300 // one a second

var (
	newTable   = regexp.MustCompile(`(?i)^CREATE\s+(\w+\s+)?TABLE\b`)
	otherTable = regexp.MustCompile(`(?i)\b(REFERENCES|INHERITS|PARTITION\s+OF)\b`)
	alone      = regexp.MustCompile(`(?i)\bCONCURRENTLY\b`)
)

// canRetry reports whether the piece may stop others while it waits for its lock.
func (p piece) canRetry() bool {
	// Nobody uses a new table yet. And a statement that must be alone cannot be in a block.
	harmless := newTable.MatchString(p.sql) && !otherTable.MatchString(p.sql)
	return p.patience == brief && !harmless && !alone.MatchString(p.sql)
}

// retry puts statements in a block that gives up soon, and tries again. A failed
// attempt leaves nothing behind, and gives all its locks back.
func retry(pieces []piece, wait time.Duration) piece {
	var body strings.Builder
	for _, p := range pieces {
		if p.sql == "BEGIN" || p.sql == "COMMIT" {
			continue
		}
		body.WriteString("      " + strings.ReplaceAll(finish(p.sql), "\n", "\n      ") + ";\n")
	}
	tag := "$retry$"
	for strings.Contains(body.String(), tag) {
		tag = "$" + tag[1:len(tag)-1] + "_$"
	}
	return piece{why: pieces[0].why, sql: fmt.Sprintf(`DO %[1]s
BEGIN
  SET LOCAL lock_timeout = '%[2]dms';
  FOR attempt IN 1..%[3]d LOOP
    BEGIN
%[4]s      EXIT;
    EXCEPTION WHEN lock_not_available THEN
      IF attempt = %[3]d THEN RAISE; END IF;
      PERFORM pg_sleep(1); -- the others go on
    END;
  END LOOP;
END %[1]s`, tag, wait.Milliseconds(), attempts, body.String())}
}

// find returns the position of a statement in the file.
func find(file string, from int, s runner.Statement) int {
	line := 0 // the position of its line
	for range s.Line - 1 {
		line += strings.IndexByte(file[line:], '\n') + 1
	}
	from = max(from, line)
	return from + strings.Index(file[from:], s.SQL)
}

const noTimeout = "SET lock_timeout = 0"

type writer struct {
	b       strings.Builder
	timeout string // the setting that is active now
	own     string // the setting for short locks: ours, or the one that the author chose
	tool    string // goose or migrate, if one of them reads the file
}

// comments copies what stands between two statements.
func (w *writer) comments(text string) {
	// The markers for long statements belong to the statement that we replace.
	text = marker.ReplaceAllString(text, "")
	if text = strings.TrimSpace(text); text != "" {
		w.b.WriteString("\n" + text + "\n")
	}
}

func (w *writer) piece(p piece) {
	if p.why != "" {
		w.b.WriteString("\n-- " + p.why + "\n")
	}
	switch {
	case setTimeout.MatchString(p.sql):
		w.own, w.timeout = p.sql, p.sql
	case p.patience == brief:
		w.set(w.own)
	case p.patience == endless:
		w.set(noTimeout)
	}
	// These tools cut the file at every semicolon.
	long := w.tool != "" && hasInnerSemicolon(p.sql)
	if long {
		w.b.WriteString("-- +" + w.tool + " StatementBegin\n")
	}
	w.b.WriteString(finish(p.sql) + ";\n")
	if long {
		w.b.WriteString("-- +" + w.tool + " StatementEnd\n")
	}
}

func (w *writer) set(timeout string) {
	if w.timeout != timeout {
		w.b.WriteString(timeout + ";\n")
		w.timeout = timeout
	}
}

// finish makes it safe to write something after a piece of SQL, which can end in
// a comment.
func finish(sql string) string {
	sql = strings.TrimSpace(sql)
	if strings.Contains(sql[strings.LastIndexByte(sql, '\n')+1:], "--") {
		return sql + "\n"
	}
	return sql
}

func hasInnerSemicolon(sql string) bool {
	// Inside a function body, which is a string.
	return strings.Contains(sql, ";")
}

// where adds a condition to an UPDATE or DELETE, and keeps the rest as written.
func where(sql, condition string) string {
	scan, err := pg.Scan(sql)
	if err != nil {
		return ""
	}
	depth := 0
	at := slices.IndexFunc(scan.Tokens, func(t *pg.ScanToken) bool {
		switch sql[t.Start:t.End] {
		case "(":
			depth++
		case ")":
			depth--
		}
		return depth == 0 && t.Token == pg.Token_WHERE
	})
	if at < 0 {
		return finish(sql) + "\n    WHERE " + condition
	}
	end := scan.Tokens[at].End
	return sql[:end] + " (" + finish(sql[end:]) + ")\n      AND " + condition
}
