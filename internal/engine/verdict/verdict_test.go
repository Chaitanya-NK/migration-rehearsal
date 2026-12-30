package verdict

import (
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

const (
	rowExclusive    runner.Mode = 3
	share           runner.Mode = 5
	accessExclusive runner.Mode = 8
)

func lock(mode runner.Mode, lasts time.Duration) []runner.Lock {
	return []runner.Lock{{Table: "orders", Mode: mode, For: lasts}}
}

func read(rows int64) []runner.Work { return []runner.Work{{Table: "orders", Read: rows}} }

func TestJudgeMigration(t *testing.T) {
	const ms = time.Millisecond
	cases := map[string]struct {
		result runner.Result
		want   Level
		text   string // of the worst finding
	}{
		"nothing happens": {runner.Result{Steps: []runner.Step{{}}}, Safe, ""},
		"fails":           {runner.Result{Problem: "line 1: oops"}, Dangerous, "fails: line 1: oops"},
		"schema too new":  {runner.Result{Problem: `line 3: column "x" already exists (42701)`}, Dangerous, "already exists (42701). The schema seems to contain this migration already"},
		"schema too old":  {runner.Result{Problem: `line 3: relation "x" does not exist (42P01)`}, Dangerous, "the schema may be too old"},
		"short lock":      {runner.Result{Steps: []runner.Step{{Locks: lock(accessExclusive, ms)}}}, Safe, "No lock_timeout"},
		"short lock that gives up": {
			runner.Result{Steps: []runner.Step{{Locks: lock(accessExclusive, ms), LockTimeout: true}}}, Safe, "",
		},
		// However quick it was here, it grows with the table.
		"short lock and many rows": {
			runner.Result{Steps: []runner.Step{{Locks: lock(share, 5*ms), Work: read(100_000)}}}, Dangerous, "stops writes to orders while it goes through",
		},
		"weak lock and many rows": {runner.Result{Steps: []runner.Step{{Locks: lock(rowExclusive, time.Hour), Work: read(100_000)}}}, Safe, ""},
		"annoying lock":           {runner.Result{Steps: []runner.Step{{Locks: lock(share, 300*ms)}}}, Risky, "for 300ms"},
		"long lock":               {runner.Result{Steps: []runner.Step{{Locks: lock(accessExclusive, 2*time.Second)}}}, Dangerous, "stops reads and writes on orders for 2s"},
		"work of a later step": {runner.Result{Steps: []runner.Step{
			{Locks: lock(accessExclusive, 50*ms)},
			{Statement: runner.Statement{Line: 7}, At: 10 * ms, Work: read(5000)},
		}}, Dangerous, "Meanwhile, line 7 goes through"},
		"work after the lock has gone": {runner.Result{Steps: []runner.Step{
			{Locks: lock(accessExclusive, 5*ms), LockTimeout: true},
			{At: 10 * ms, Work: read(5000)},
		}}, Safe, ""},
		"queue behind a slow query": {
			runner.Result{SlowQuery: 9 * time.Second, Steps: []runner.Step{
				{Took: 5004 * ms, Queued: 5 * time.Second, QueuedFor: "orders", Locks: lock(accessExclusive, 5004*ms)},
			}}, Dangerous, "waited 5s for a slow query on orders, and everyone who needs orders waited behind it. Its own work took only 4ms",
		},
		"queue that stops nobody": {
			runner.Result{SlowQuery: 9 * time.Second, Steps: []runner.Step{
				{Took: 5004 * ms, Queued: 5 * time.Second, QueuedFor: "orders", Locks: lock(rowExclusive, 5004*ms)},
			}}, Safe, "",
		},
		"gives up": {
			runner.Result{SlowQuery: 9 * time.Second, Problem: "line 1: canceling statement due to lock timeout (55P03)", Steps: []runner.Step{{}}}, Risky, "This gives up",
		},
		"many changes": {
			runner.Result{Steps: []runner.Step{{Work: []runner.Work{{Table: "orders", Changed: 4000}}}}}, Risky, "changes 4000 rows of orders",
		},
		"many changes and a long wait": {runner.Result{Steps: []runner.Step{{
			Work:  []runner.Work{{Table: "orders", Changed: 4000}},
			Waits: []runner.Wait{{Table: "orders", Longest: 3 * time.Second}},
		}}}, Dangerous, "longest wait was 3s"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := Judge(c.result, time.Time{}, nil, DefaultLimits())
			text := ""
			if len(got.Findings) > 0 {
				text = got.Findings[0].Text
			}
			if got.Level != c.want || !strings.Contains(text, c.text) || (c.text == "" && text != "") {
				t.Errorf("got %s because of %q, want %s because of %q", got.Level, text, c.want, c.text)
			}
		})
	}
}

func TestJudgeTraffic(t *testing.T) {
	const s = time.Second
	good := traffic.Operation{Kind: traffic.Read, Table: "orders"}
	bad := traffic.Operation{Kind: traffic.Read, Table: "products"}
	worse := traffic.Operation{Kind: traffic.Write, Table: "products"}
	always := traffic.Operation{Kind: traffic.Write, Table: "broken"}
	started := time.Now()
	change := func(table string) runner.Step {
		return runner.Step{LockTimeout: true, Locks: []runner.Lock{{Table: table, Mode: accessExclusive}}}
	}
	steps := []runner.Step{change("orders"), change("products"), change("orders")}
	// The migration runs from second 3 to second 5.
	got := Judge(runner.Result{Start: started.Add(3 * s), Took: 2 * s, Steps: steps}, started, []traffic.Sample{
		{Operation: good, At: 1 * s, Took: time.Millisecond},
		{Operation: bad, At: 1 * s, Took: time.Millisecond},
		{Operation: worse, At: 1 * s, Took: time.Millisecond},
		{Operation: always, At: 1 * s, Took: time.Millisecond, Err: "no such luck"},
		{Operation: good, At: 4 * s, Took: s},
		{Operation: worse, At: 4 * s, Took: time.Millisecond, Err: "gone"},
		{Operation: bad, At: 6 * s, Took: time.Millisecond, Err: "gone"},
		{Operation: always, At: 6 * s, Took: time.Millisecond, Err: "no such luck"},
	}, DefaultLimits())
	if len(got.Findings) != 1 || got.Level != Dangerous || got.Findings[0].Step != 1 || !strings.Contains(got.Findings[0].Text, "(read products, write products): gone") {
		t.Errorf("findings = %+v, want one about products", got.Findings)
	}
	want := map[traffic.Operation]struct {
		slowest time.Duration
		broken  int
	}{good: {s, 0}, bad: {0, 1}, worse: {time.Millisecond, 1}, always: {0, 0}}
	for _, i := range got.Impact {
		if w := want[i.Operation]; i.During.Max != w.slowest || i.Broken != w.broken || i.Before.Requests != 1 {
			t.Errorf("%v: %+v, want %+v", i.Operation, i, w)
		}
	}
}

func TestLimits(t *testing.T) {
	const ms = time.Millisecond
	limits := Limits{Risky: 500 * ms, Dangerous: 3 * time.Second}
	waits := func(d time.Duration) runner.Step {
		return runner.Step{Waits: []runner.Wait{{Table: "orders", Longest: d}}}
	}
	for name, c := range map[string]struct {
		step runner.Step
		want Level
	}{
		"below both":       {runner.Step{Locks: lock(share, 499*ms)}, Safe},
		"risky":            {runner.Step{Locks: lock(share, 500*ms)}, Risky},
		"still risky":      {runner.Step{Locks: lock(share, 2*time.Second)}, Risky},
		"dangerous":        {runner.Step{Locks: lock(share, 3*time.Second)}, Dangerous},
		"short row wait":   {waits(300 * ms), Safe},
		"row wait":         {waits(2 * time.Second), Risky},
		"long row wait":    {waits(3 * time.Second), Dangerous},
		"grows with table": {runner.Step{Locks: lock(share, ms), Work: read(100_000)}, Dangerous},
	} {
		if got := Judge(runner.Result{Steps: []runner.Step{c.step}}, time.Time{}, nil, limits); got.Level != c.want {
			t.Errorf("%s: got %+v, want %s", name, got, c.want)
		}
	}
}
