// Package app holds the use cases, and the interfaces they need from outside.
//
// Adapters implement these interfaces. This package never imports an adapter.
package app

import (
	"context"
	"time"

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
