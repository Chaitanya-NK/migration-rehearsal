package message

import (
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/account"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

func contains(t *testing.T, name, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s has no %q:\n%s", name, want, text)
		}
	}
}

func TestInvitation(t *testing.T) {
	m, err := Invitation(account.Invitation{
		Organization: account.Organization{Name: "<b>North</b>\r\nBcc: x@y"}, Role: account.Viewer, Login: "mei", Email: "mei@x", InvitedBy: "Asha",
		ExpiresAt: time.Date(2027, 1, 3, 9, 30, 0, 0, time.UTC),
	}, "https://r.example/invite/SECRET")
	if err != nil || m.To != "mei@x" || m.Subject != "Asha invited you to <b>North</b> Bcc: x@y" {
		t.Errorf("%q, %q, %v", m.To, m.Subject, err)
	}
	contains(t, "text", m.Text, "https://r.example/invite/SECRET", "GitHub account mei", "3 January 2027, 09:30 UTC", "read every report")
	contains(t, "html", m.HTML, `href="https://r.example/invite/SECRET"`, "&lt;b&gt;North")
	if strings.Contains(m.HTML, "<b>North") {
		t.Error("the name of a team became HTML")
	}
}

func TestRehearsalOver(t *testing.T) {
	r := rehearsal.Rehearsal{ID: "r1", Spec: rehearsal.Spec{Name: "add_index"}, Project: "storefront", Status: rehearsal.Finished, Verdict: "dangerous"}
	r.PullRequest = &rehearsal.PullRequest{Repository: "asha/storefront", Number: 12}
	report := &rehearsal.Report{Findings: []rehearsal.Finding{{Text: "This stops writes."}, {Text: "second"}}, Safer: &rehearsal.Safer{SQL: "x"}}
	m, err := RehearsalOver(News{Rehearsal: r, Report: report, Team: "Northwind"}, "a@x", "https://r.example/")
	if err != nil || m.Subject != "add_index is dangerous" {
		t.Errorf("%q, %v", m.Subject, err)
	}
	contains(t, "text", m.Text, "We rehearsed pull request #12 of asha/storefront in storefront.", "This stops writes.", "safer version", "https://r.example/rehearsals/r1", "https://r.example/settings")
	r.Status, r.Verdict, r.Problem, r.PullRequest = rehearsal.Failed, "", "No such type.", nil
	m, err = RehearsalOver(News{Rehearsal: r, StartedBy: "Asha"}, "a@x", "https://r.example")
	if err != nil || m.Subject != "add_index has no result" {
		t.Errorf("%q, %v", m.Subject, err)
	}
	contains(t, "text", m.Text, "Asha rehearsed it in storefront. It could not finish:", "No such type.")
	r.Name = strings.Repeat("é", 300)
	if m, _ := RehearsalOver(News{Rehearsal: r}, "a@x", ""); len([]rune(m.Subject)) != maxSubject {
		t.Errorf("a subject of %d characters", len([]rune(m.Subject)))
	}
}
