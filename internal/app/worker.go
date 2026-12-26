package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

const maxAttempts = 3

var (
	errLostJob = errors.New("another worker has taken over")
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
}

// Run works until ctx ends.
func (w Worker) Run(ctx context.Context) error {
	ready := true
	for ctx.Err() == nil {
		if err := w.Rehearser.Ready(ctx); err != nil {
			if ready && ctx.Err() == nil { // say it once, not every few seconds
				w.Log.WarnContext(ctx, "cannot run rehearsals", "error", err)
			}
			ready = false
		} else {
			ready = true
			job, err := w.Jobs.Claim(ctx, w.ID, w.Lease)
			if err != nil && ctx.Err() == nil {
				w.Log.WarnContext(ctx, "could not look for work", "error", err)
			}
			if job != nil {
				w.work(ctx, *job)
				continue
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(w.Poll):
		}
	}
	return nil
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
		// The other worker records the result.
	case err == nil:
		saveErr = w.Jobs.Finish(saveCtx, job, report)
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

	report, err := w.Rehearser.Rehearse(ctx, job.Spec, func(line string) { log.DebugContext(ctx, "progress", "line", line) })
	if err != nil && ctx.Err() != nil {
		return report, context.Cause(ctx) //nolint:wrapcheck // work tells the causes apart
	}
	return report, err
}

func (w Worker) keepLease(ctx context.Context, job Job, log *slog.Logger, cancel context.CancelCauseFunc) {
	tick := time.NewTicker(w.Lease / 4)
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
