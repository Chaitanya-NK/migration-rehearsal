// Package app holds the use cases, and the interfaces they need from outside.
//
// Adapters implement these interfaces. This package never imports an adapter.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

// Clock returns the current time. Tests replace it with a fixed one.
type Clock func() time.Time

// Pinger checks that a dependency answers.
type Pinger interface {
	Ping(ctx context.Context) error
}

// HeartbeatStore keeps the last sign of life from each worker.
type HeartbeatStore interface {
	Record(ctx context.Context, hb system.Heartbeat) error
	// Latest returns nil when no worker has reported.
	Latest(ctx context.Context) (*system.Heartbeat, error)
	DeleteBefore(ctx context.Context, t time.Time) (int64, error)
}

// RehearsalStore keeps the rehearsals. Everything that takes an organization
// behaves as if those of other organizations did not exist.
type RehearsalStore interface {
	Create(ctx context.Context, r rehearsal.Rehearsal) error
	// Get returns nil when there is no such rehearsal.
	Get(ctx context.Context, orgID, id string) (*rehearsal.Rehearsal, error)
	// List returns the newest first. It leaves out the SQL, which can be large.
	List(ctx context.Context, orgID string, filter rehearsal.Filter, limit int) ([]rehearsal.Rehearsal, error)
	// Stats covers this many days, and the first of them begins at since.
	Stats(ctx context.Context, orgID string, since time.Time, days int) (rehearsal.Stats, error)
	// Cancel reports whether there was still something to cancel.
	Cancel(ctx context.Context, orgID, id string) (bool, error)
	// Report returns nil when there is no report.
	Report(ctx context.Context, orgID, id string) (*rehearsal.Report, error)
	// Status is empty when there is no such rehearsal.
	Status(ctx context.Context, orgID, id string) (rehearsal.Status, error)
	// Events returns those with an ID above after, in order. Call Status first, to
	// check that the organization may see them.
	Events(ctx context.Context, id string, after int64) ([]rehearsal.Event, error)
}

// Job is a rehearsal that a worker has taken.
type Job struct {
	rehearsal.Rehearsal
	WorkerID string
	Attempt  int // 1 for the first
}

// ErrJobGone means that the job no longer belongs to this worker.
var ErrJobGone = errors.New("the job belongs to somebody else now")

// JobQueue hands out rehearsals to workers. Every method with a Job returns
// ErrJobGone, and changes nothing, once another worker has taken over or somebody
// has cancelled the rehearsal.
type JobQueue interface {
	// Claim takes the oldest job that is free. It returns nil when there is none.
	Claim(ctx context.Context, workerID string, lease time.Duration) (*Job, error)
	// Recover frees the jobs that this worker had when it crashed.
	Recover(ctx context.Context, workerID string) error
	// Extend keeps the job for another lease.
	Extend(ctx context.Context, job Job, lease time.Duration) error
	// Release puts the job back, for any worker to take after the delay.
	Release(ctx context.Context, job Job, attempts int, delay time.Duration) error
	// Append saves an event, for others to follow.
	Append(ctx context.Context, job Job, event rehearsal.Event) error
	// Finish saves the report. If next is not nil, it also creates that rehearsal.
	Finish(ctx context.Context, job Job, report rehearsal.Report, next *rehearsal.Rehearsal) error
	// Fail ends the rehearsal without a report. The problem is shown to the user.
	Fail(ctx context.Context, job Job, problem string) error
}

// Rehearser runs a rehearsal in a sandbox.
type Rehearser interface {
	Ready(ctx context.Context) error
	// Clean removes the sandboxes that this worker left behind when it crashed.
	Clean(ctx context.Context) error
	// Rehearse returns a rehearsal.UnusableError if trying again makes no sense.
	// On receives everything that happens. It can be called by two goroutines at once.
	Rehearse(ctx context.Context, spec rehearsal.Spec, on func(rehearsal.Event)) (rehearsal.Report, error)
}
