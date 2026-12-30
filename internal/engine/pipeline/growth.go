package pipeline

import (
	"cmp"
	"slices"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/seed"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/verdict"
)

// Growth says how the times grow with the table. It comes from two rehearsals
// that differ only in the number of rows.
type Growth struct {
	Blocked, Took time.Duration // with the larger table
	// What a million more rows add. It is zero if the time does not depend on the
	// number of rows.
	BlockedPerMillion, TookPerMillion time.Duration
}

// noise is a difference that says nothing, and that would become huge if we
// stretched it to a large table.
const noise = 25 * time.Millisecond

// MainTable returns the table that decides how long the migration takes: the one with
// the most work. If there was none, it is the one with the longest lock, or else the
// largest one.
func MainTable(out Outcome) seed.Result {
	weights := map[string][2]int64{} // the work, and the time of the lock
	for _, step := range out.Migration.Steps {
		for _, work := range step.Work {
			w := weights[work.Table]
			w[0] += work.Read + work.Changed
			weights[work.Table] = w
		}
		for _, lock := range step.Locks {
			w := weights[lock.Table]
			w[1] = max(w[1], int64(lock.For))
			weights[lock.Table] = w
		}
	}
	if len(out.Tables) == 0 {
		return seed.Result{}
	}
	return slices.MaxFunc(out.Tables, func(a, b seed.Result) int {
		x, y := weights[a.Table], weights[b.Table]
		return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(a.Rows, b.Rows))
	})
}

// Compare compares the same migration with few and with many rows.
func Compare(small runner.Result, smallRows int64, large runner.Result, largeRows int64) Growth {
	perMillion := func(a, b time.Duration) time.Duration {
		if b-a < noise || largeRows <= smallRows {
			return 0
		}
		return time.Duration(float64(b-a) / float64(largeRows-smallRows) * 1e6)
	}
	out := Growth{Blocked: verdict.Blocked(large.Steps), Took: large.Took, TookPerMillion: perMillion(small.Took, large.Took)}
	// A lock grows only if work on many rows happens under it.
	if verdict.BlocksForLong(large.Steps) {
		out.BlockedPerMillion = perMillion(verdict.Blocked(small.Steps), out.Blocked)
	}
	return out
}
