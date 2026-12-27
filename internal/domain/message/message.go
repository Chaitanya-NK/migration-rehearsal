// Package message writes the emails that we send.
package message

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Email is one message for one person.
type Email struct {
	ID       string // only when it is in the outbox
	To       string
	Subject  string
	Text     string
	HTML     string
	Attempts int // how often we have tried, with this one
}

// letter is what all our emails look like.
type letter struct {
	Title      string
	Paragraphs []string
	Quote      string // text from somebody else, such as a finding
	After      string // follows the quote
	Button     string
	URL        string
	Footer     string
}

var page = template.Must(template.New("email").Parse(`<!doctype html>
<html lang="en"><body style="margin:0;padding:24px;background:#f2f8fa;font-family:Inter,Segoe UI,Arial,sans-serif;color:#0f2530">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center">
<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="max-width:560px;width:100%;background:#ffffff;border:1px solid #d5e2e7;border-radius:16px"><tr><td style="padding:28px">
<p style="margin:0 0 20px;font-size:14px;font-weight:600;color:#0f7490">Rehearsal</p>
<h1 style="margin:0 0 16px;font-size:22px;line-height:28px">{{.Title}}</h1>
{{range .Paragraphs}}<p style="margin:0 0 16px;font-size:15px;line-height:23px">{{.}}</p>
{{end}}{{if .Quote}}<p style="margin:0 0 16px;padding:12px 16px;font-size:14px;line-height:21px;background:#eaf1f4;border-radius:10px">{{.Quote}}</p>
{{end}}{{if .After}}<p style="margin:0 0 16px;font-size:15px;line-height:23px">{{.After}}</p>
{{end}}<p style="margin:24px 0 8px"><a href="{{.URL}}" style="display:inline-block;padding:12px 20px;background:#0f7490;color:#ffffff;font-size:15px;font-weight:600;text-decoration:none;border-radius:10px">{{.Button}}</a></p>
</td></tr></table>
<p style="max-width:560px;margin:16px auto 0;font-size:12px;line-height:18px;color:#5b7480">{{.Footer}}</p>
</td></tr></table></body></html>
`))

func (l letter) email(to, subject string) (Email, error) {
	var html bytes.Buffer
	if err := page.Execute(&html, l); err != nil {
		return Email{}, fmt.Errorf("write the email: %w", err)
	}
	parts := append([]string{l.Title}, l.Paragraphs...)
	if l.Quote != "" {
		parts = append(parts, l.Quote)
	}
	if l.After != "" {
		parts = append(parts, l.After)
	}
	parts = append(parts, l.Button+": "+l.URL, "--\n"+l.Footer)
	return Email{To: to, Subject: header(subject), Text: strings.Join(parts, "\n\n") + "\n", HTML: html.String()}, nil
}

const maxSubject = 150

// header keeps a subject on one line, whatever people call their things.
func header(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == ' ' }), " ")
	if utf8.RuneCountInString(s) > maxSubject {
		return string([]rune(s)[:maxSubject-1]) + "…"
	}
	return s
}

var abilities = map[account.Role]string{
	account.Owner: "As an owner, you can do everything and manage the people.", account.Member: "As a member, you can start rehearsals and change projects.",
	account.Viewer: "As a viewer, you can read every report.",
}

// Invitation asks somebody to join a team. The URL holds a secret.
func Invitation(in account.Invitation, url string) (Email, error) {
	l := letter{
		Title: "Join " + in.Organization.Name,
		Paragraphs: []string{
			in.InvitedBy + " invited you to " + in.Organization.Name + " on Migration Rehearsal. It tests database migrations before they run in production.",
			abilities[in.Role],
		},
		Button: "Join the team", URL: url,
		Footer: "The link works for one person, until " + in.ExpiresAt.UTC().Format("2 January 2006, 15:04") + " UTC. If you do not know " + in.InvitedBy + ", you can ignore this email.",
	}
	if in.Login != "" {
		l.Paragraphs = append(l.Paragraphs, "Sign in with the GitHub account "+in.Login+".")
	}
	return l.email(in.Email, in.InvitedBy+" invited you to "+in.Organization.Name)
}

// News is about a rehearsal that has just ended.
type News struct {
	Rehearsal rehearsal.Rehearsal
	Report    *rehearsal.Report // nil if it failed
	Team      string
	StartedBy string // the name of a user; empty for a pull request
}

var verdicts = map[rehearsal.Verdict]string{rehearsal.VerdictSafe: "safe", rehearsal.VerdictRisky: "risky", rehearsal.VerdictDangerous: "dangerous"}

// RehearsalOver tells somebody how a rehearsal ended. The site is the address of the console.
func RehearsalOver(n News, to, site string) (Email, error) {
	r, site := n.Rehearsal, strings.TrimSuffix(site, "/")
	l := letter{
		Button: "Open the report", URL: site + "/rehearsals/" + r.ID,
		Footer: "You get this because of your settings in " + n.Team + ". Change them at " + site + "/settings.",
	}
	project := ""
	if r.Project != "" {
		project = " in " + r.Project
	}
	where := "Somebody rehearsed it" + project + "."
	if pr := r.PullRequest; pr != nil {
		where = fmt.Sprintf("We rehearsed pull request #%d of %s%s.", pr.Number, pr.Repository, project)
	} else if n.StartedBy != "" {
		where = n.StartedBy + " rehearsed it" + project + "."
	}
	if n.Report == nil {
		l.Title, l.Quote, l.Button = r.Name+" has no result", r.Problem, "Open the rehearsal"
		l.Paragraphs = []string{where + " It could not finish:"}
	} else {
		l.Title = r.Name + " is " + verdicts[r.Verdict]
		l.Paragraphs = []string{where}
		if len(n.Report.Findings) > 0 && r.Verdict != rehearsal.VerdictSafe {
			l.Quote = n.Report.Findings[0].Text // the worst one
		}
		if n.Report.Safer != nil && n.Report.Safer.SQL != "" {
			l.After = "The report also has a safer version."
		}
	}
	return l.email(to, l.Title)
}
