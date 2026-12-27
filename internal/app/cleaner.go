package app

import (
	"context"
	"log/slog"
	"time"
)

// Cleaner deletes the rehearsals that are older than their team wants to keep them.
type Cleaner struct {
	// DeleteOld removes at most this many, and returns how many it was.
	DeleteOld func(ctx context.Context, now time.Time, atMost int) (int, error)
	Now       Clock
	Log       *slog.Logger
	Every     time.Duration
}

const cleanAtOnce = 100

// Run cleans up now and then, until ctx ends.
func (c Cleaner) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if n, err := c.Clean(ctx); err != nil && ctx.Err() == nil {
			c.Log.WarnContext(ctx, "could not delete old rehearsals", "error", err)
		} else if n > 0 {
			c.Log.InfoContext(ctx, "deleted old rehearsals", "count", n)
		}
		select {
		case <-ctx.Done():
		case <-time.After(c.Every):
		}
	}
	return nil
}

// Clean deletes everything that is too old, and returns how much it was.
func (c Cleaner) Clean(ctx context.Context) (total int, err error) {
	for {
		n, err := c.DeleteOld(ctx, c.Now(), cleanAtOnce)
		total += n
		if err != nil || n < cleanAtOnce {
			return total, err
		}
	}
}
