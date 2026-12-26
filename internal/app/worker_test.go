package app_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// fakeQueue hands out one job and writes down what happens to it.
type fakeQueue struct {
	attempt int  // of the job; 0 when there is no job
	safer   bool // whether the user wants a safer version
	extend  error
	story   []string
}

func (q *fakeQueue) note(format string, args ...any) error {
	q.story = append(q.story, fmt.Sprintf(format, args...))
	return nil
}

func (q *fakeQueue) Claim(_ context.Context, worker string, _ time.Duration) (*app.Job, error) {
	if q.attempt == 0 {
		return nil, nil //nolint:nilnil // documented on the port
	}
	job := &app.Job{WorkerID: worker, Attempt: q.attempt, Rehearsal: rehearsal.Rehearsal{ID: "original"}}
	job.Settings.Safer = q.safer
	q.attempt = 0
	return job, nil
}

func (q *fakeQueue) Recover(context.Context, string) error { return nil }

func (q *fakeQueue) Extend(context.Context, app.Job, time.Duration) error { return q.extend }

func (q *fakeQueue) Release(_ context.Context, _ app.Job, attempts int, delay time.Duration) error {
	return q.note("released after %d attempts, for %s", attempts, delay)
}

func (q *fakeQueue) Append(_ context.Context, _ app.Job, e rehearsal.Event) error {
	return q.note("event %s", e.Text)
}

func (q *fakeQueue) Finish(_ context.Context, _ app.Job, r rehearsal.Report, next *rehearsal.Rehearsal) error {
	if next != nil {
		return q.note("finished %s, next %s of %s: %s", r.Verdict, next.ID, next.SaferOf, next.MigrationSQL)
	}
	return q.note("finished %s", r.Verdict)
}

func (q *fakeQueue) Fail(_ context.Context, _ app.Job, problem string) error {
	return q.note("failed: %s", problem)
}

type fakeRehearser struct {
	ready error
	clean error
	says  string
	takes time.Duration
	err   error
}

func (r fakeRehearser) Ready(context.Context) error { return r.ready }

func (r fakeRehearser) Clean(context.Context) error { return r.clean }

func (r fakeRehearser) Rehearse(ctx context.Context, _ rehearsal.Spec, on func(rehearsal.Event)) (rehearsal.Report, error) {
	if r.says != "" {
		on(rehearsal.Event{Text: r.says})
	}
	select {
	case <-ctx.Done():
		return rehearsal.Report{}, fmt.Errorf("stopped: %w", ctx.Err())
	case <-time.After(r.takes):
		return rehearsal.Report{Verdict: rehearsal.VerdictRisky, Safer: &rehearsal.Safer{SQL: "better"}}, r.err
	}
}

func TestWorker(t *testing.T) {
	broken := errors.New("docker has a problem")
	tests := map[string]struct {
		queue     fakeQueue
		rehearser fakeRehearser
		want      []string
	}{
		"nothing to do":      {fakeQueue{}, fakeRehearser{}, nil},
		"finishes":           {fakeQueue{attempt: 1}, fakeRehearser{takes: time.Minute}, []string{"finished risky"}},
		"safer version":      {fakeQueue{attempt: 1, safer: true}, fakeRehearser{}, []string{"finished risky, next new of original: better"}},
		"saves events first": {fakeQueue{attempt: 1}, fakeRehearser{says: "hello"}, []string{"event hello", "finished risky"}},
		"docker is missing":  {fakeQueue{attempt: 1}, fakeRehearser{ready: broken}, nil},
		"cannot clean up":    {fakeQueue{attempt: 1}, fakeRehearser{clean: broken}, nil},
		"bad schema":         {fakeQueue{attempt: 1}, fakeRehearser{err: &rehearsal.UnusableError{Text: "Bad schema."}}, []string{"failed: Bad schema."}},
		"first problem":      {fakeQueue{attempt: 1}, fakeRehearser{err: broken}, []string{"released after 1 attempts, for 10s"}},
		"second problem":     {fakeQueue{attempt: 2}, fakeRehearser{err: broken}, []string{"released after 2 attempts, for 20s"}},
		"third problem":      {fakeQueue{attempt: 3}, fakeRehearser{err: broken}, []string{"failed: Something went wrong on our side, 3 times in a row."}},
		"crashed too often":  {fakeQueue{attempt: 4}, fakeRehearser{}, []string{"failed: The worker stopped unexpectedly, several times. Try fewer rows."}},
		"takes too long":     {fakeQueue{attempt: 1}, fakeRehearser{takes: 2 * time.Hour}, []string{"failed: The rehearsal was stopped after 20m0s. Try fewer rows."}},
		"cancelled":          {fakeQueue{attempt: 1, extend: app.ErrJobGone}, fakeRehearser{takes: time.Minute}, nil},
		"cannot reach queue": {fakeQueue{attempt: 1, extend: broken}, fakeRehearser{takes: time.Minute}, nil},
		// Being stopped does not count as an attempt.
		"is stopped": {fakeQueue{attempt: 2}, fakeRehearser{takes: 19 * time.Minute}, []string{"released after 1 attempts, for 0s"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			// Inside, time is not real, so half an hour passes at once.
			synctest.Test(t, func(t *testing.T) {
				stopAfter := 30 * time.Minute
				if name == "is stopped" {
					stopAfter = 5 * time.Minute
				}
				ctx, cancel := context.WithTimeout(t.Context(), stopAfter)
				defer cancel()
				err := app.Worker{
					Jobs: &tc.queue, Rehearser: tc.rehearser, Log: slog.New(slog.DiscardHandler), ID: "w1",
					Poll: 2 * time.Second, Lease: 30 * time.Second, Limit: 20 * time.Minute, Now: time.Now, NewID: func() string { return "new" },
				}.Run(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if !slices.Equal(tc.queue.story, tc.want) {
					t.Errorf("got %q, want %q", tc.queue.story, tc.want)
				}
			})
		})
	}
}
