package pullrequest

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/project"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Check is what we do for the last commit of a pull request.
type Check struct {
	ID        string
	ProjectID string
	Name      string // GitHub shows it in the list of checks
	Number    int
	Title     string // of the pull request
	HeadSHA   string
	// Connection is as it was when we saw the commit.
	Connection project.Connection
	Sections   []Section // empty if the pull request adds no migration
	// Problem says why we cannot rehearse the migrations. It is for the user.
	Problem     string
	RehearsalID string // empty if there is nothing to rehearse
	OrgID       string // the owner of the rehearsal; only when reading
	GitHubID    int64  // 0 until GitHub knows the check
	Reported    string // the State that GitHub knows
	CreatedAt   time.Time
}

// CheckName is the same for every pull request of a project, so that a branch rule
// can require it.
func CheckName(projectName string) string { return "Migration rehearsal (" + projectName + ")" }

// State names everything that a report depends on. When it changes, there is news.
// The query ClaimCheck builds the same words.
func State(r, safer *rehearsal.Rehearsal) string {
	if r == nil {
		return "nothing"
	}
	if safer != nil && safer.Status.Over() {
		return string(r.Status) + ", safer " + string(safer.Status)
	}
	return string(r.Status)
}

// Conclusion is how GitHub shows a check that has ended.
type Conclusion string

// The conclusions that we use. Only a failure can stop a merge.
const (
	Success    Conclusion = "success"
	Neutral    Conclusion = "neutral"
	Failure    Conclusion = "failure"
	Skipped    Conclusion = "skipped"
	Cancelled  Conclusion = "cancelled"
	Waiting    Conclusion = "" // it has not started
	InProgress Conclusion = "in_progress"
)

// Result is what we tell GitHub.
type Result struct {
	Conclusion Conclusion
	Title      string
	Summary    string // Markdown, like Text
	Text       string
	Remarks    []Remark
	URL        string // the full report; empty if GitHub should not link to it
}

// Remark appears next to a line of a file.
type Remark struct {
	Path      string
	Line      int
	Dangerous bool
	Title     string
	Text      string
}

// Outcome is what has become of the rehearsal so far. Everything can be nil.
type Outcome struct {
	Rehearsal   *rehearsal.Rehearsal
	Report      *rehearsal.Report
	Safer       *rehearsal.Rehearsal
	SaferReport *rehearsal.Report
}

// Describe puts the outcome into words. The site is the address of the console.
func (c Check) Describe(o Outcome, site string) Result {
	bad := Neutral
	if c.Connection.FailDangerous {
		bad = Failure
	}
	r := o.Rehearsal
	switch {
	case c.Problem != "":
		return Result{Conclusion: bad, Title: "It cannot be rehearsed", Summary: c.words(c.Problem)}
	case r == nil:
		where := "this repository"
		if c.Connection.Folder != "" {
			where = code(c.Connection.Folder)
		}
		return Result{Conclusion: Skipped, Title: "No new migrations", Summary: "This pull request adds no .sql files to " + where + "."}
	}
	out := Result{}
	link := strings.TrimSuffix(site, "/") + "/rehearsals/" + r.ID
	if strings.HasPrefix(link, "https://") {
		out.URL = link
	}
	open := "\n\n[Open the rehearsal](" + link + ")"
	if out.URL == "" {
		open += " (this address only works on the computer that runs Migration Rehearsal)"
	}
	switch r.Status {
	case rehearsal.Queued:
		out.Title, out.Summary = "Waiting to start", code(r.Name)+" is in the queue."+open
	case rehearsal.Running:
		out.Conclusion, out.Title, out.Summary = InProgress, "Running", "Running "+code(r.Name)+" on a throwaway database with traffic."+open
	case rehearsal.Cancelled:
		out.Conclusion, out.Title, out.Summary = Cancelled, "Cancelled", "Somebody stopped the rehearsal, or a newer commit replaced it."+open
	case rehearsal.Failed:
		out.Conclusion, out.Title = bad, "There is no result"
		out.Summary = plain(r.Problem) + "\n\nIf the schema of the project is older than this branch, upload a new one and push again." + open
	case rehearsal.Finished:
		if o.Report == nil { // it cannot happen, but a crash would be worse
			out.Conclusion, out.Title, out.Summary = Neutral, "Finished", "The report is missing."+open
			break
		}
		out.Conclusion = map[rehearsal.Verdict]Conclusion{rehearsal.VerdictSafe: Success, rehearsal.VerdictDangerous: bad}[r.Verdict]
		if out.Conclusion == "" {
			out.Conclusion = Neutral
		}
		c.explain(&out, o, link, open)
	}
	return out
}

var verdicts = map[rehearsal.Verdict]string{rehearsal.VerdictSafe: "Safe", rehearsal.VerdictRisky: "Risky", rehearsal.VerdictDangerous: "Dangerous"}

const (
	maxTitle   = 120
	maxRemarks = 50     // GitHub accepts no more at once
	maxRows    = 100    // in the table
	maxSQL     = 60_000 // GitHub accepts 65535 characters
)

func (c Check) explain(out *Result, o Outcome, link, open string) {
	report := *o.Report
	out.Title = verdicts[report.Verdict]
	// The first finding is the worst one.
	if len(report.Findings) > 0 && report.Verdict != rehearsal.VerdictSafe {
		out.Title += ": " + shorten(oneLine(c.relocate(report.Findings[0].Text)), maxTitle)
	}
	var s strings.Builder
	if wait := report.LongestWaitMs(); wait > 0 {
		s.WriteString("The slowest request during the migration took " + milliseconds(wait) + ".\n\n")
	}
	if len(report.Findings) == 0 {
		s.WriteString("We found nothing to worry about.\n")
	} else {
		s.WriteString("| Level | Where | What we found |\n| --- | --- | --- |\n")
	}
	for i, f := range report.Findings {
		if i == maxRows {
			s.WriteString("\nThe report has more.\n")
			break
		}
		file, line := c.where(report, f)
		where := "Everything"
		if line > 0 {
			where = fmt.Sprintf("%s, line %d", code(file), line)
		}
		level := verdicts[rehearsal.Verdict(f.Level)]
		if level == "" {
			level = "Note"
		} else if line > 0 && f.Level != string(rehearsal.VerdictSafe) && len(out.Remarks) < maxRemarks {
			out.Remarks = append(out.Remarks, Remark{Path: file, Line: line, Dangerous: f.Level == string(rehearsal.VerdictDangerous), Title: level, Text: c.relocate(f.Text)})
		}
		fmt.Fprintf(&s, "| %s | %s | %s |\n", level, where, c.words(f.Text))
	}
	if report.Safer != nil && report.Safer.SQL != "" {
		switch {
		case o.Safer != nil && o.SaferReport != nil:
			fmt.Fprintf(&s, "\nWe wrote a safer version and rehearsed it: **%s**. [Compare the two](%s?view=compare)", verdicts[o.SaferReport.Verdict], link)
		case o.Safer != nil && !o.Safer.Status.Over():
			s.WriteString("\nWe wrote a safer version, and rehearse it now.")
		default:
			s.WriteString("\nWe wrote a safer version, but have not rehearsed it.")
		}
		if len(report.Safer.SQL) <= maxSQL {
			fence := "```"
			for strings.Contains(report.Safer.SQL, fence) {
				fence += "`"
			}
			out.Text = "### Safer version\n\n" + fence + "sql\n" + strings.TrimRight(report.Safer.SQL, "\n") + "\n" + fence
		}
	}
	out.Summary = s.String() + open
}

func (c Check) where(report rehearsal.Report, f rehearsal.Finding) (file string, line int) {
	if f.Statement < 1 || f.Statement > len(report.Statements) {
		return "", 0
	}
	return Locate(c.Sections, report.Statements[f.Statement-1].Line)
}

var lineNumber = regexp.MustCompile(`\bline (\d+):`)

// relocate turns a line of the joined SQL into one of a file.
func (c Check) relocate(text string) string {
	if len(c.Sections) < 2 {
		return text
	}
	return lineNumber.ReplaceAllStringFunc(text, func(found string) string {
		line, err := strconv.Atoi(lineNumber.FindStringSubmatch(found)[1])
		file, at := Locate(c.Sections, line)
		if err != nil || at == 0 {
			return found
		}
		return fmt.Sprintf("%s, line %d:", path.Base(file), at)
	})
}

func (c Check) words(text string) string { return plain(c.relocate(text)) }

func milliseconds(ms float64) string {
	if ms >= 1000 {
		return fmt.Sprintf("%.1f s", ms/1000)
	}
	return fmt.Sprintf("%.0f ms", max(ms, 1))
}

var escape = strings.NewReplacer(
	"\\", `\\`, "|", `\|`, "<", "&lt;", "[", `\[`, "]", `\]`, "`", "\\`", "*", `\*`, "_", `\_`, "~", `\~`, "@", "@\u200b", "\r", "", "\n", "<br>",
)

// plain keeps a text from becoming Markdown, or from calling somebody.
func plain(s string) string { return escape.Replace(s) }

// code is for names and paths. A backtick would end the code early.
func code(s string) string {
	return "`" + strings.NewReplacer("`", "'", "|", `\|`, "\n", " ").Replace(s) + "`"
}
