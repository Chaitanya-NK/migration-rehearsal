package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

const (
	maxAttempts = 3
	checkEvery  = 2 * time.Second // so that cancelling is quick
)

var (
	errLostJob = errors.New("the job was cancelled, or another worker has it")
	errTooLong = errors.New("the rehearsal takes too long")
)

// Worker runs the rehearsals that wait, one at a time. Two at once would slow
// each other down, and spoil the measurements.
type Worker struct {
	Jobs      JobQueue
	Rehearser Rehearser
	Log       *slog.Logger
	ID        string
	Poll      time.Duration // how often to look for work
	Lease     time.Duration // others may take over a job when we are silent for this long
	Limit     time.Duration // for one rehearsal
	Now       Clock
	NewID     func() string // as in Rehearsals
}

// Run works until ctx ends.
func (w Worker) Run(ctx context.Context) error {
	started, healthy := false, true
	for ctx.Err() == nil {
		job, err := w.next(ctx, &started)
		if err != nil && healthy && ctx.Err() == nil { // say it once, not every few seconds
			w.Log.WarnContext(ctx, "cannot run rehearsals", "error", err)
		}
		healthy = err == nil
		if job != nil {
			w.work(ctx, *job)
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.Poll):
		}
	}
	return nil
}

// next returns a job, or nil when there is none. The first time, it cleans up
// what an earlier worker with this ID left behind, if that one crashed.
func (w Worker) next(ctx context.Context, started *bool) (*Job, error) {
	if err := w.Rehearser.Ready(ctx); err != nil {
		return nil, err
	}
	if !*started {
		if err := errors.Join(w.Rehearser.Clean(ctx), w.Jobs.Recover(ctx, w.ID)); err != nil {
			return nil, err
		}
		*started = true
	}
	return w.Jobs.Claim(ctx, w.ID, w.Lease)
}

// work runs one rehearsal and records how it ended.
func (w Worker) work(ctx context.Context, job Job) {
	log := w.Log.With("rehearsal_id", job.ID, "attempt", job.Attempt)
	start := time.Now()
	log.InfoContext(ctx, "rehearsal started")
	var report rehearsal.Report
	err := error(&rehearsal.UnusableError{Text: "The worker stopped unexpectedly, several times. Try fewer rows."})
	if job.Attempt <= maxAttempts {
		report, err = w.rehearse(ctx, job, log)
	}

	// Record the result even when we are being stopped.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var unusable *rehearsal.UnusableError
	var saveErr error
	switch {
	case errors.Is(err, errLostJob):
		// Whoever took the job away has already recorded why.
	case err == nil:
		var next *rehearsal.Rehearsal
		if job.Settings.Safer {
			next = job.SaferVersion(report, w.NewID(), w.Now())
		}
		saveErr = w.Jobs.Finish(saveCtx, job, report, next)
	case errors.As(err, &unusable):
		saveErr = w.Jobs.Fail(saveCtx, job, unusable.Text)
	case errors.Is(err, errTooLong):
		saveErr = w.Jobs.Fail(saveCtx, job, fmt.Sprintf("The rehearsal was stopped after %s. Try fewer rows.", w.Limit))
	case ctx.Err() != nil:
		// We are being stopped, which is not the fault of the job.
		saveErr = w.Jobs.Release(saveCtx, job, job.Attempt-1, 0)
	case job.Attempt < maxAttempts:
		saveErr = w.Jobs.Release(saveCtx, job, job.Attempt, time.Duration(job.Attempt)*10*time.Second)
	default:
		saveErr = w.Jobs.Fail(saveCtx, job, fmt.Sprintf("Something went wrong on our side, %d times in a row.", maxAttempts))
	}
	if saveErr != nil {
		log.ErrorContext(ctx, "could not record the result", "error", saveErr)
	}
	log.InfoContext(ctx, "rehearsal ended", "verdict", report.Verdict, "took", time.Since(start).Round(time.Millisecond).String(), "error", err)
}

// rehearse runs the rehearsal, and keeps telling the queue that we are alive.
func (w Worker) rehearse(ctx context.Context, job Job, log *slog.Logger) (rehearsal.Report, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	limit := time.AfterFunc(w.Limit, func() { cancel(errTooLong) })
	defer limit.Stop()
	go w.keepLease(ctx, job, log, cancel)

	on, flush := w.saveEvents(ctx, job, log)
	report, err := w.Rehearser.Rehearse(ctx, job.Spec, on)
	flush()
	if err != nil && ctx.Err() != nil {
		return report, context.Cause(ctx) //nolint:wrapcheck // work tells the causes apart
	}
	return report, err
}

// saveEvents saves events in the background, so that a slow database cannot slow
// down a measurement. Call flush after the last one.
func (w Worker) saveEvents(ctx context.Context, job Job, log *slog.Logger) (on func(rehearsal.Event), flush func()) {
	queue, done := make(chan rehearsal.Event, 1000), make(chan struct{})
	go func() {
		defer close(done)
		for event := range queue {
			if err := w.Jobs.Append(ctx, job, event); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "could not save an event", "error", err)
			}
		}
	}()
	on = func(event rehearsal.Event) {
		select {
		case queue <- event:
		default: // the live view may miss something, but the rehearsal goes on
		}
	}
	return on, func() { close(queue); <-done }
}

func (w Worker) keepLease(ctx context.Context, job Job, log *slog.Logger, cancel context.CancelCauseFunc) {
	tick := time.NewTicker(min(checkEvery, w.Lease/4))
	defer tick.Stop()
	safe := time.Now().Add(w.Lease) // until then, nobody can have taken over
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		asked := time.Now()
		err := w.Jobs.Extend(ctx, job, w.Lease)
		switch {
		case err == nil:
			safe = asked.Add(w.Lease)
		case errors.Is(err, ErrJobGone) || time.Now().After(safe):
			cancel(errLostJob)
			return
		case ctx.Err() == nil:
			log.WarnContext(ctx, "could not extend the lease", "error", err)
		}
	}
}
