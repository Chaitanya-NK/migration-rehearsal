// Package pullrequest knows which migrations a pull request adds, and what to say
// about them on GitHub.
package pullrequest

import (
	"cmp"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PullRequest is one that is open.
type PullRequest struct {
	Number  int
	Title   string
	HeadSHA string // its last commit
	Fork    bool   // it comes from another repository
}

// File is a migration in a pull request.
type File struct {
	Path string
	SQL  string
}

// Section says where a file begins in the SQL of all of them.
type Section struct {
	Path string `json:"path"`
	Line int    `json:"line"` // of its first line, from 1
}

// Migration is everything that a pull request adds, in one piece. Later files often
// need what earlier ones create.
type Migration struct {
	Name     string
	SQL      string
	Sections []Section
	// NoTransaction means that a file asks its migration tool for this.
	NoTransaction bool
}

// Migrations picks the migrations in a folder, and sorts them in the order in which
// a migration tool runs them. It leaves out those that undo something.
func Migrations(paths []string, folder string) []string {
	var out []string
	for _, p := range paths {
		name := strings.ToLower(path.Base(p))
		inside := folder == "" || strings.HasPrefix(p, folder+"/")
		if inside && strings.HasSuffix(name, ".sql") && !strings.HasSuffix(name, ".down.sql") && name != "down.sql" {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, byNumber)
	return out
}

// byNumber puts V2 before V10.
func byNumber(a, b string) int {
	x, y := a, b
	for x != "" && y != "" {
		m, n := digits(x), digits(y)
		if m > 0 && n > 0 {
			p, q := strings.TrimLeft(x[:m], "0"), strings.TrimLeft(y[:n], "0")
			if c := cmp.Or(cmp.Compare(len(p), len(q)), cmp.Compare(p, q)); c != 0 {
				return c
			}
			x, y = x[m:], y[n:]
			continue
		}
		if x[0] != y[0] {
			return cmp.Compare(x[0], y[0])
		}
		x, y = x[1:], y[1:]
	}
	return cmp.Or(cmp.Compare(len(x), len(y)), cmp.Compare(a, b))
}

func digits(s string) int {
	if end := strings.IndexFunc(s, func(r rune) bool { return r < '0' || r > '9' }); end >= 0 {
		return end
	}
	return len(s)
}

var (
	// Goose, sql-migrate and dbmate keep the way back in the same file.
	wayBack = regexp.MustCompile(`(?mi)^[ \t]*--[ \t]*(\+(goose|migrate)[ \t]+down|migrate:down)\b`)
	// They also know a comment for a file that must not run in a transaction.
	noTransaction = regexp.MustCompile(`(?mi)^[ \t]*--[ \t]*(\+goose[ \t]+no[ \t]+transaction\b|\+migrate[ \t]+up[ \t]+notransaction\b|migrate:up\b.*\btransaction:false\b)`)
)

// Combine joins the files. They keep their lines, so that we can point at them later.
func Combine(files []File) Migration {
	var out Migration
	var sql strings.Builder
	line := 1
	for _, f := range files {
		text := strings.ReplaceAll(strings.TrimPrefix(f.SQL, "\ufeff"), "\r\n", "\n")
		if at := wayBack.FindStringIndex(text); at != nil {
			text = text[:at[0]]
		}
		out.NoTransaction = out.NoTransaction || noTransaction.MatchString(text)
		if len(files) > 1 {
			text = "-- " + oneLine(f.Path) + "\n" + closed(strings.TrimSpace("x" + text)[1:]) + "\n\n"
			out.Sections = append(out.Sections, Section{Path: f.Path, Line: line + 1})
		} else {
			out.Sections = append(out.Sections, Section{Path: f.Path, Line: line})
		}
		sql.WriteString(text)
		line += strings.Count(text, "\n")
	}
	out.SQL, out.Name = sql.String(), name(files)
	return out
}

// closed adds the last semicolon if it may be missing. One too many is harmless.
func closed(sql string) string {
	last := sql[strings.LastIndexByte(sql, '\n')+1:]
	if strings.HasSuffix(last, ";") && !strings.Contains(last, "--") {
		return sql
	}
	return sql + "\n;"
}

// Locate finds a line in the original files. It returns 0 if there is no such line.
func Locate(sections []Section, line int) (file string, at int) {
	for _, s := range sections {
		if line >= s.Line {
			file, at = s.Path, line-s.Line+1
		}
	}
	return file, at
}

const maxName = 80

func name(files []File) string {
	if len(files) == 0 {
		return ""
	}
	first := strings.TrimSuffix(path.Base(files[0].Path), path.Ext(files[0].Path))
	first = strings.TrimSuffix(first, ".up")
	if first == "migration" || first == "up" { // Prisma and Diesel name the folder instead
		if folder := path.Base(path.Dir(files[0].Path)); folder != "." {
			first = folder
		}
	}
	first = shorten(oneLine(first), maxName)
	switch len(files) {
	case 1:
		return first
	case 2:
		return first + " and 1 more"
	default:
		return first + " and " + strconv.Itoa(len(files)-1) + " more"
	}
}

func shorten(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit-1]) + "…"
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
