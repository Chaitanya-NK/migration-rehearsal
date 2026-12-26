package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
)

// Jobs implements app.JobQueue.
type Jobs struct {
	db beginner
	q  *dbgen.Queries
}

// beginner is a pool or a transaction.
type beginner interface {
	dbgen.DBTX
	Begin(ctx context.Context) (pgx.Tx, error)
}

// NewJobs returns a queue that uses db.
func NewJobs(db beginner) Jobs { return Jobs{db: db, q: dbgen.New(db)} }

// Claim takes the oldest free job, or returns nil when there is none.
func (j Jobs) Claim(ctx context.Context, workerID string, lease time.Duration) (*app.Job, error) {
	row, err := j.q.ClaimJob(ctx, dbgen.ClaimJobParams{WorkerID: workerID, LeaseSeconds: lease.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("claim a job: %w", err)
	}
	return &app.Job{Rehearsal: toRehearsal(row.Rehearsal), WorkerID: workerID, Attempt: int(row.Attempts)}, nil
}

// Recover frees the jobs that this worker had when it crashed.
func (j Jobs) Recover(ctx context.Context, workerID string) error {
	if _, err := j.q.FreeJobsOfWorker(ctx, workerID); err != nil {
		return fmt.Errorf("free the jobs of %s: %w", workerID, err)
	}
	return nil
}

// Extend keeps the job for another lease.
func (j Jobs) Extend(ctx context.Context, job app.Job, lease time.Duration) error {
	n, err := j.q.ExtendJob(ctx, dbgen.ExtendJobParams{
		ID: uuid.MustParse(job.ID), WorkerID: job.WorkerID, Attempt: attempt(job.Attempt), LeaseSeconds: lease.Seconds(),
	})
	return stillOurs("extend the lease", n, err)
}

// Release puts the job back in the queue.
func (j Jobs) Release(ctx context.Context, job app.Job, attempts int, delay time.Duration) error {
	n, err := j.q.ReleaseJob(ctx, dbgen.ReleaseJobParams{
		ID: uuid.MustParse(job.ID), WorkerID: job.WorkerID, Attempt: attempt(job.Attempt),
		AttemptsLeftBehind: attempt(attempts), DelaySeconds: delay.Seconds(),
	})
	return stillOurs("release the job", n, err)
}

// Append saves an event.
func (j Jobs) Append(ctx context.Context, job app.Job, event rehearsal.Event) error {
	var traffic []byte
	if event.Traffic != nil {
		var err error
		if traffic, err = json.Marshal(event.Traffic); err != nil {
			return fmt.Errorf("write the event: %w", err)
		}
	}
	n, err := j.q.AppendEvent(ctx, dbgen.AppendEventParams{
		ID: uuid.MustParse(job.ID), WorkerID: job.WorkerID, Attempt: attempt(job.Attempt),
		At: event.At, Stage: string(event.Stage), Text: event.Text, Traffic: traffic,
	})
	return stillOurs("save the event", n, err)
}

// Finish saves the report, removes the job, and creates the next rehearsal, if
// there is one. It does all of it or nothing.
func (j Jobs) Finish(ctx context.Context, job app.Job, report rehearsal.Report, next *rehearsal.Rehearsal) error {
	document, err := json.Marshal(report)
	if err != nil {
		return fmt.Errorf("write the report: %w", err)
	}
	return pgx.BeginFunc(ctx, j.db, func(tx pgx.Tx) error { //nolint:wrapcheck // the errors inside say what happened
		n, err := j.q.WithTx(tx).FinishJob(ctx, dbgen.FinishJobParams{
			ID: uuid.MustParse(job.ID), WorkerID: job.WorkerID, Attempt: attempt(job.Attempt),
			Report: document, Verdict: string(report.Verdict), LongestWaitMs: report.LongestWaitMs(),
		})
		if err := stillOurs("save the report", n, err); err != nil || next == nil {
			return err
		}
		return NewRehearsals(tx).Create(ctx, *next)
	})
}

// Fail records why there is no report, and removes the job.
func (j Jobs) Fail(ctx context.Context, job app.Job, problem string) error {
	n, err := j.q.FailJob(ctx, dbgen.FailJobParams{
		ID: uuid.MustParse(job.ID), WorkerID: job.WorkerID, Attempt: attempt(job.Attempt), Problem: problem,
	})
	return stillOurs("save the problem", n, err)
}

// stillOurs turns "no row matched" into app.ErrJobGone.
func stillOurs(what string, rows int64, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if rows == 0 {
		return app.ErrJobGone
	}
	return nil
}

func attempt(n int) int32 { return int32(n) } //nolint:gosec // never more than a handful
