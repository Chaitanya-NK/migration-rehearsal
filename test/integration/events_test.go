package integration

import (
	"bufio"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/apiclient"
)

// follow reads a live stream until its end. It returns the events and the data of
// the last message. The function each may be nil.
func follow(t *testing.T, address site, id string, after int64, each func(apiclient.RehearsalEvent)) ([]apiclient.RehearsalEvent, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address.URL+"/api/v1/rehearsals/"+id+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	if after > 0 {
		req.Header.Set("Last-Event-ID", strconv.FormatInt(after, 10))
	}
	res, err := address.Browser.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("status %d, Content-Type %q", res.StatusCode, ct)
	}
	var events []apiclient.RehearsalEvent
	last := false
	lines := bufio.NewScanner(res.Body)
	for lines.Scan() {
		data, isData := strings.CutPrefix(lines.Text(), "data: ")
		switch {
		case lines.Text() == "event: end":
			last = true
		case isData && last:
			return events, data
		case isData:
			var event apiclient.RehearsalEvent
			if err := json.Unmarshal([]byte(data), &event); err != nil {
				t.Fatalf("%v: %s", err, data)
			}
			events = append(events, event)
			if each != nil {
				each(event)
			}
		}
	}
	t.Fatalf("the stream broke off after %d events: %v", len(events), lines.Err())
	return nil, ""
}

func TestEventsContinueWhereTheyStopped(t *testing.T) {
	_, address, pool := newAPI(t)
	jobs, id := postgres.NewJobs(pool), addRehearsal(t, pool)
	claim := func() app.Job {
		t.Helper()
		job, err := jobs.Claim(t.Context(), "w", time.Minute)
		if err != nil || job == nil {
			t.Fatal(job, err)
		}
		return *job
	}
	say := func(job app.Job, text string) error {
		return jobs.Append(t.Context(), job, rehearsal.Event{At: time.Now(), Stage: rehearsal.StageData, Text: text})
	}
	texts := func(events []apiclient.RehearsalEvent) string {
		var out []string
		for _, e := range events {
			out = append(out, e.Text)
		}
		return strings.Join(out, " ")
	}

	first := claim()
	if err := say(first, "forgotten"); err != nil {
		t.Fatal(err)
	}
	if err := jobs.Release(t.Context(), first, 1, 0); err != nil {
		t.Fatal(err)
	}
	second := claim()
	if err := say(first, "too late"); err == nil {
		t.Error("a worker that lost the job can still add events")
	}
	for _, text := range []string{"one", "two", "three"} {
		if err := say(second, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := jobs.Fail(t.Context(), second, "over"); err != nil {
		t.Fatal(err)
	}

	all, end := follow(t, address, id, 0, nil)
	if texts(all) != "one two three" || end != `{"status":"failed"}` {
		t.Fatalf("got %q and %s", texts(all), end)
	}
	if rest, _ := follow(t, address, id, all[0].Id, nil); texts(rest) != "two three" {
		t.Errorf("after the first event, got %q", texts(rest))
	}

	res, err := address.Browser.Get(address.URL + "/api/v1/rehearsals/" + uuid.NewString() + "/events") //nolint:noctx // a test
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Errorf("unknown rehearsal: status %d", res.StatusCode)
	}
}

func TestFollowARealRehearsal(t *testing.T) {
	engine := newEngine(t)
	client, address, pool := newAPI(t)
	res, err := client.CreateRehearsalWithResponse(t.Context(), apiclient.NewRehearsal{
		Name: "n", SchemaSql: ptr("CREATE TABLE a (id int PRIMARY KEY, n int)"),
		MigrationSql: "BEGIN; LOCK TABLE a; SELECT pg_sleep(2.5); COMMIT",
	})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create: %v, %s", err, res.Body)
	}
	startWorker(t, engine, pool, uuid.NewString())

	live, stuck := 0, false
	events, end := follow(t, address, res.JSON201.Id.String(), 0, func(e apiclient.RehearsalEvent) {
		if time.Since(e.At) < 2*time.Second {
			live++
		}
		if e.Traffic != nil && len(e.Traffic.Stuck) > 0 && e.Traffic.Stuck[0].Table == "a" && e.Stage == "migration" {
			stuck = true
		}
	})
	if end != `{"status":"finished"}` {
		t.Errorf("end = %s", end)
	}
	var stages []apiclient.RehearsalStage
	for _, e := range events {
		if len(stages) == 0 || stages[len(stages)-1] != e.Stage {
			stages = append(stages, e.Stage)
		}
	}
	if !slices.Equal(stages, []apiclient.RehearsalStage{"sandbox", "data", "baseline", "migration", "recovery"}) {
		t.Errorf("stages = %v", stages)
	}
	if !stuck {
		t.Error("nobody saw that the requests were stuck")
	}
	if live < len(events)*3/4 {
		t.Errorf("only %d of %d events came while they were new", live, len(events))
	}
}
