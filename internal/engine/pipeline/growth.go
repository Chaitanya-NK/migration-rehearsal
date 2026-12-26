package pipeline

import (
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/runner"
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
