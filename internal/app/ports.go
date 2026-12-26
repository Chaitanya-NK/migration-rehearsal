// Package app holds the use cases, and the interfaces they need from outside.
//
// Adapters implement these interfaces. This package never imports an adapter.
package app

import (
	"context"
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

// RehearsalStore keeps the rehearsals.
type RehearsalStore interface {
	Create(ctx context.Context, r rehearsal.Rehearsal) error
	// Get returns nil when there is no such rehearsal.
	Get(ctx context.Context, id string) (*rehearsal.Rehearsal, error)
	// List returns the newest first, and only those older than before. An empty
	// before means all of them. It leaves out the SQL, which can be large.
	List(ctx context.Context, before string, limit int) ([]rehearsal.Rehearsal, error)
}
