package seed

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	pg "github.com/sqlc-dev/oliphant"
	"github.com/sqlc-dev/oliphant/parser"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
)

// Rows in a dump look like this. They are not SQL, so they must be found first.
var copyRows = regexp.MustCompile(`(?mi)^COPY\s.+\sFROM\s+stdin;`)

var errHasRows = errors.New("The file contains rows of data, and we do not want them. Make it again with pg_dump --schema-only.") //nolint:staticcheck // people read this

// CountTables reads a dump without running it. Its errors are for the user.
func CountTables(dump string) (int, error) {
	if copyRows.MatchString(dump) {
		return 0, errHasRows
	}
	statements, err := runner.Split(psqlOnly.ReplaceAllString(dump, ""))
	if err != nil {
		return 0, fmt.Errorf("The schema cannot be read: %w.", err) //nolint:staticcheck // people read this
	}
	tables := 0
	for _, s := range statements { // one by one, because the parser is slow with long files
		tree, err := pg.Parse(s.SQL)
		if err != nil {
			return 0, explainSyntax(s, err)
		}
		switch node := tree.Stmts[0].Stmt.Node.(type) {
		case *pg.Node_InsertStmt:
			return 0, errHasRows
		case *pg.Node_CreateStmt:
			if node.CreateStmt.Partbound == nil { // a partition is a part of another table
				tables++
			}
		}
	}
	if tables == 0 {
		return 0, errors.New("The schema has no tables.") //nolint:staticcheck // people read this
	}
	return tables, nil
}

func explainSyntax(s runner.Statement, err error) error {
	line, text := s.Line, err.Error()
	var bad *parser.Error
	if errors.As(err, &bad) {
		text = bad.Message
		if letters := []rune(s.SQL); bad.Cursorpos > 0 && bad.Cursorpos <= len(letters) {
			line += strings.Count(string(letters[:bad.Cursorpos-1]), "\n")
		}
	}
	return fmt.Errorf("The schema cannot be read: line %d: %s.", line, text) //nolint:staticcheck // people read this
}
