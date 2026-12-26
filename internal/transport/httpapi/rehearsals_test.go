package httpapi

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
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
		Requests: []rehearsal.RequestReport{{Kind: "write", Table: "a", UsualMs: 1, SlowestMs: 9, Failed: 4, Troubles: []rehearsal.Trouble{{Kind: "waited", FromMs: -1, ToMs: 8, Requests: 3, LongestMs: 9}}}, {Kind: "read"}},
		Tables:   []rehearsal.TableReport{{Name: "a", Rows: 5}},
		Safer:    &rehearsal.Safer{SQL: "SELECT 2", Changes: []rehearsal.Note{{Line: 2, Text: "text"}}, Advice: []rehearsal.Note{}},
		Growth:   &rehearsal.Growth{SmallerRows: 1, Rows: 5, BlockedMs: 2, MigrationMs: 3, BlockedMsPerMillion: 4, MigrationMsPerMillion: 6},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := out.Statements[0]
	if out.Verdict != "dangerous" || !out.Verdict.Valid() || !out.Findings[0].Level.Valid() || !out.Requests[0].Kind.Valid() ||
		s.TookMs != 3.5 || !s.Locks[0].BlocksWrites || s.Waits[0].For != "a row" || out.Requests[0].Failed != 4 || !out.Requests[0].Troubles[0].Kind.Valid() || out.Requests[1].Troubles == nil || out.Tables[0].Rows != 5 ||
		out.Safer.Sql != "SELECT 2" || out.Safer.Changes[0].Line != 2 || out.Growth.MigrationMsPerMillion != 6 {
		t.Errorf("toReport() = %+v", out)
	}
}

func TestEventMatchesTheContract(t *testing.T) {
	event := rehearsal.Event{
		ID: 7, At: time.Now(), Stage: rehearsal.StageMigration, Text: "text",
		Traffic: &rehearsal.Traffic{Answered: 9, Failed: 1, SlowestMs: 2.5, Stuck: []rehearsal.Stuck{{Kind: "write", Table: "a", Requests: 3, LongestMs: 4}}},
	}
	data, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var out oas.RehearsalEvent
	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.Id != 7 || !out.Stage.Valid() || out.Traffic.SlowestMs != 2.5 || out.Traffic.Stuck[0].Requests != 3 || !out.Traffic.Stuck[0].Kind.Valid() {
		t.Errorf("event = %+v", out)
	}
}
