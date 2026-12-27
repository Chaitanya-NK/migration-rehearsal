package runner

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Statement is one SQL command from the migration file.
type Statement struct {
	SQL  string
	Line int // where it starts in the file
}

// Tools such as goose, sql-migrate and dbmate keep the way back in the same file.
var wayBack = regexp.MustCompile(`(?mi)^--\s*(\+goose |\+migrate |migrate:)down\b`)

// Split cuts a file into statements. It looks for semicolons, except inside
// strings, comments, brackets and function bodies.
func Split(file string) ([]Statement, error) {
	if at := wayBack.FindStringIndex(file); at != nil {
		file = file[:at[0]]
	}
	var out []Statement
	start, startLine := -1, 0 // where the current statement began
	line, counted := 1, 0     // the line of the last statement, so that we count each line once
	brackets, atomic, lastWord := 0, 0, ""
	for i := 0; i < len(file); {
		size, comment, err := token(file, i)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineAt(file, i), err)
		}
		text := file[i : i+size]
		blank := comment || strings.TrimSpace(text) == ""
		switch {
		case blank:
		case text == ";" && brackets <= 0 && atomic == 0:
			if start >= 0 {
				out = append(out, Statement{SQL: file[start:i], Line: startLine})
			}
			start, brackets, lastWord = -1, 0, ""
		default:
			if start < 0 {
				if text == `\` {
					return nil, fmt.Errorf("line %d: commands of psql, such as \\set, are not supported", lineAt(file, i))
				}
				line += strings.Count(file[counted:i], "\n")
				start, startLine, counted = i, line, i
			}
			word := strings.ToUpper(text)
			switch {
			case text == "(":
				brackets++
			case text == ")":
				brackets--
			// A function body may be written as BEGIN ATOMIC ...; ...; END.
			case word == "ATOMIC" && lastWord == "BEGIN", word == "CASE" && atomic > 0:
				atomic++
			case word == "END" && atomic > 0:
				atomic--
			}
			lastWord = word
		}
		i += size
	}
	if start >= 0 {
		out = append(out, Statement{SQL: strings.TrimSpace(file[start:]), Line: startLine})
	}
	if len(out) == 0 {
		return nil, errors.New("the migration has no statements")
	}
	return out, nil
}

func lineAt(file string, i int) int { return 1 + strings.Count(file[:i], "\n") }

var (
	wordStart = regexp.MustCompile(`^[\pL_][\pL\pN_$]*`)
	dollarTag = regexp.MustCompile(`^\$([\pL_][\pL\pN_]*)?\$`)
	// In E'...' a backslash protects the next character.
	escaped = regexp.MustCompile(`(?s)^[eE]'(?:[^'\\]|\\.|'')*'`)
)

// token returns the length of the string, comment, word or character at i.
func token(file string, i int) (size int, comment bool, err error) {
	rest := file[i:]
	until := func(open, end, what string) (int, bool, error) {
		if n := strings.Index(rest[len(open):], end); n >= 0 {
			return len(open) + n + len(end), false, nil
		}
		return 0, false, fmt.Errorf("this %s never ends", what)
	}
	switch {
	case strings.HasPrefix(rest, "--"):
		if n := strings.IndexByte(rest, '\n'); n >= 0 {
			return n, true, nil
		}
		return len(rest), true, nil
	case strings.HasPrefix(rest, "/*"):
		size, err := blockComment(rest)
		return size, true, err
	case rest[0] == '\'':
		return until("'", "'", "string") // '' inside a string looks like two strings, which is fine
	case rest[0] == '"':
		return until(`"`, `"`, "quoted name")
	case rest[0] == '$':
		if tag := dollarTag.FindString(rest); tag != "" {
			return until(tag, tag, "string")
		}
	case strings.HasPrefix(rest, "E'"), strings.HasPrefix(rest, "e'"):
		if s := escaped.FindString(rest); s != "" {
			return len(s), false, nil
		}
		return 0, false, errors.New("this string never ends")
	}
	return max(1, len(wordStart.FindString(rest))), false, nil
}

// blockComment knows that comments can contain comments.
func blockComment(s string) (int, error) {
	depth := 0
	for i := 0; i+1 < len(s); i++ {
		switch s[i : i+2] {
		case "/*":
			depth++
			i++
		case "*/":
			depth--
			i++
			if depth == 0 {
				return i + 1, nil
			}
		}
	}
	return 0, errors.New("this comment never ends")
}
