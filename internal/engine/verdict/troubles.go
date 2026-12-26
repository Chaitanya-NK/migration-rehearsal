package verdict

import (
	"cmp"
	"slices"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

// Trouble is a time in which the requests of one operation waited, or failed.
type Trouble struct {
	Failed   bool          // they got an error; otherwise they waited
	From, To time.Duration // since the start of the migration
	Requests int
	Longest  time.Duration
}

// waited is how long a request takes before we call it waiting.
const waited = 100 * time.Millisecond

// findTroubles joins the bad requests of one operation into periods. Requests that
// were over before the migration started do not count.
func findTroubles(samples []traffic.Sample, start time.Duration) []Trouble {
	var out []Trouble
	for _, failed := range []bool{false, true} {
		var bad []traffic.Sample
		for _, s := range samples {
			if s.At+s.Took >= start && (s.Err != "") == failed && (failed || s.Took >= waited) {
				bad = append(bad, s)
			}
		}
		slices.SortFunc(bad, func(a, b traffic.Sample) int { return cmp.Compare(a.At, b.At) })
		first := len(out)
		for _, s := range bad {
			from, to := s.At-start, s.At+s.Took-start
			// Failing requests are quick, so there are gaps between them. A shorter gap
			// than a second still belongs to the same trouble.
			gap := time.Duration(0)
			if failed {
				gap = time.Second
			}
			if len(out) == first || from > out[len(out)-1].To+gap {
				out = append(out, Trouble{Failed: failed, From: from, To: to})
			}
			t := &out[len(out)-1]
			t.To = max(t.To, to)
			t.Longest = max(t.Longest, s.Took)
			t.Requests++
		}
	}
	return out
}
