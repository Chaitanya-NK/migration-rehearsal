package traffic

import (
	"testing"
	"time"
)

func TestSummarize(t *testing.T) {
	read, write := Operation{Read, "orders"}, Operation{Write, "orders"}
	samples := []Sample{
		{Operation: write, Took: 3 * time.Second, Err: "first"},
		{Operation: write, Took: time.Second, Err: "second"},
		{Operation: write, Took: 2 * time.Second, Unfinished: true},
	}
	for i := 200; i > 0; i-- {
		samples = append(samples, Sample{Operation: read, Took: time.Duration(i) * time.Millisecond})
	}

	got := Summarize(samples)
	want := []Stats{
		{Operation: write, Requests: 3, Failed: 2, Unfinished: 1, FirstError: "first", Median: 2 * time.Second, P99: 3 * time.Second, Max: 3 * time.Second},
		{Operation: read, Requests: 200, Median: 100 * time.Millisecond, P99: 198 * time.Millisecond, Max: 200 * time.Millisecond},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("Summarize() =\n%+v, want\n%+v", got, want)
	}
	if len(Summarize(nil)) != 0 {
		t.Error("no samples must give no stats")
	}
}
