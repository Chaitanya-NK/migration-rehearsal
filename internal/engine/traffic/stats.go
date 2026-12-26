package traffic

import (
	"math"
	"slices"
	"time"
)

// Stats sum up all requests of one operation.
type Stats struct {
	Operation
	Requests   int
	Failed     int
	Unfinished int
	FirstError string
	Median     time.Duration
	P99        time.Duration // 99 of 100 requests were at least this fast
	Max        time.Duration
}

// Summarize returns one Stats for each operation, in the order of first use.
func Summarize(samples []Sample) []Stats {
	var order []Operation
	groups := map[Operation][]Sample{}
	for _, s := range samples {
		if groups[s.Operation] == nil {
			order = append(order, s.Operation)
		}
		groups[s.Operation] = append(groups[s.Operation], s)
	}

	out := make([]Stats, 0, len(order))
	for _, op := range order {
		stats := Stats{Operation: op, Requests: len(groups[op])}
		took := make([]time.Duration, 0, stats.Requests)
		for _, s := range groups[op] {
			took = append(took, s.Took)
			if s.Unfinished {
				stats.Unfinished++
			}
			if s.Err != "" {
				stats.Failed++
				if stats.FirstError == "" {
					stats.FirstError = s.Err
				}
			}
		}
		slices.Sort(took)
		stats.Median, stats.P99, stats.Max = percentile(took, 50), percentile(took, 99), took[len(took)-1]
		out = append(out, stats)
	}
	return out
}

// percentile expects sorted values, and at least one.
func percentile(sorted []time.Duration, p float64) time.Duration {
	return sorted[int(math.Ceil(p/100*float64(len(sorted))))-1]
}
