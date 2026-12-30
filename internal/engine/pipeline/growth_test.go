package pipeline

import (
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
)

func TestGrowth(t *testing.T) {
	const ms = time.Millisecond
	run := func(took, held time.Duration, read int64) runner.Result {
		return runner.Result{Took: took, Steps: []runner.Step{{
			Took: took, Locks: []runner.Lock{{Table: "a", Mode: 8, For: held}}, Work: []runner.Work{{Table: "a", Read: read}},
		}}}
	}
	cases := map[string]struct {
		small, large    runner.Result
		blocked, longer time.Duration // per million rows
	}{
		"works under the lock":      {run(100*ms, 100*ms, 20_000), run(500*ms, 500*ms, 100_000), 5 * time.Second, 5 * time.Second},
		"does not read under it":    {run(100*ms, 2*ms, 0), run(500*ms, 40*ms, 0), 0, 5 * time.Second},
		"a tiny difference":         {run(2*ms, 2*ms, 20_000), run(9*ms, 9*ms, 100_000), 0, 0},
		"faster with the big table": {run(500*ms, 500*ms, 20_000), run(400*ms, 400*ms, 100_000), 0, 0},
	}
	for name, c := range cases {
		got := Compare(c.small, 20_000, c.large, 100_000)
		if got.BlockedPerMillion != c.blocked || got.TookPerMillion != c.longer || got.Took != c.large.Took {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestMainTable(t *testing.T) {
	tables := []seed.Result{{Table: "huge", Rows: 900}, {Table: "busy", Rows: 50}, {Table: "locked", Rows: 10}}
	busy, locked := []runner.Work{{Table: "busy", Read: 40, Changed: 10}}, []runner.Lock{{Table: "locked", For: time.Second}}
	cases := map[string]struct {
		steps []runner.Step
		want  string
	}{
		"the most work":    {[]runner.Step{{Work: busy, Locks: locked}}, "busy"},
		"the longest lock": {[]runner.Step{{Locks: locked}}, "locked"},
		"nothing":          {nil, "huge"},
	}
	for name, c := range cases {
		if got := MainTable(Outcome{Tables: tables, Migration: runner.Result{Steps: c.steps}}); got.Table != c.want {
			t.Errorf("%s: got %s, want %s", name, got.Table, c.want)
		}
	}
}
