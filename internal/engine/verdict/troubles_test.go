package verdict

import (
	"slices"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/engine/traffic"
)

func TestFindTroubles(t *testing.T) {
	const ms = time.Millisecond
	at := func(from, took time.Duration, err string) traffic.Sample {
		return traffic.Sample{At: from * ms, Took: took * ms, Err: err}
	}
	// The migration starts after 3 seconds.
	got := findTroubles([]traffic.Sample{
		at(1000, 500, ""),   // over before it started
		at(2900, 400, ""),   // was on its way when it started
		at(3100, 250, ""),   // waits together with the one before
		at(3200, 5, ""),     // normal
		at(4000, 150, ""),   // waits again, later
		at(5000, 2, "gone"), // fails
		at(5400, 2, "gone"),
		at(9000, 2, "gone"), // fails again, much later
	}, 3000*ms)
	want := []Trouble{
		{From: -100 * ms, To: 350 * ms, Requests: 2, Longest: 400 * ms},
		{From: 1000 * ms, To: 1150 * ms, Requests: 1, Longest: 150 * ms},
		{Failed: true, From: 2000 * ms, To: 2402 * ms, Requests: 2, Longest: 2 * ms},
		{Failed: true, From: 6000 * ms, To: 6002 * ms, Requests: 1, Longest: 2 * ms},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if got := findTroubles(nil, 0); len(got) != 0 {
		t.Errorf("no requests have %d troubles", len(got))
	}
}
