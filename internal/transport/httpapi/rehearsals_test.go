package httpapi

import (
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// The report travels as the same JSON from the worker to the browser. This fails
// when somebody changes only one of the two types.
func TestReportMatchesTheContract(t *testing.T) {
	out, err := toReport(rehearsal.Report{
		Verdict:  rehearsal.VerdictDangerous,
		Findings: []rehearsal.Finding{{Level: "note", Statement: 1, Text: "text"}},
		Statements: []rehearsal.StatementReport{{
			SQL: "SELECT 1", Line: 2, StartedMs: 1, TookMs: 3.5, QueuedMs: 1,
			Locks: []rehearsal.LockReport{{Table: "a", Mode: "SHARE", BlocksWrites: true, HeldMs: 3}},
			Waits: []rehearsal.WaitReport{{Table: "a", For: "a row", LongestMs: 2}},
		}},
		Requests: []rehearsal.RequestReport{{Kind: "write", Table: "a", UsualMs: 1, SlowestMs: 9, Failed: 4}},
		Tables:   []rehearsal.TableReport{{Name: "a", Rows: 5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := out.Statements[0]
	if out.Verdict != "dangerous" || !out.Verdict.Valid() || !out.Findings[0].Level.Valid() || !out.Requests[0].Kind.Valid() ||
		s.TookMs != 3.5 || !s.Locks[0].BlocksWrites || s.Waits[0].For != "a row" || out.Requests[0].Failed != 4 || out.Tables[0].Rows != 5 {
		t.Errorf("toReport() = %+v", out)
	}
}
