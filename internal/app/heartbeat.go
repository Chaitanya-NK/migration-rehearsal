package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

const forgetWorkersAfter = 24 * time.Hour

// Heartbeat tells the rest of the service that this worker is alive.
type Heartbeat struct {
	Store    HeartbeatStore
	Now      Clock
	Log      *slog.Logger
	WorkerID string
	Version  string
	Interval time.Duration
}

// Run reports until ctx ends. A failed report is logged and tried again at the
// next tick, so a short database outage does not stop the worker.
func (h Heartbeat) Run(ctx context.Context) error {
	if n, err := h.Store.DeleteBefore(ctx, h.Now().Add(-forgetWorkersAfter)); err != nil {
		h.Log.WarnContext(ctx, "could not remove old workers", "error", err)
	} else if n > 0 {
		h.Log.InfoContext(ctx, "removed old workers", "count", n)
	}

	tick := time.NewTicker(h.Interval)
	defer tick.Stop()
	for {
		if err := h.beat(ctx); err != nil && ctx.Err() == nil {
			h.Log.WarnContext(ctx, "heartbeat failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

func (h Heartbeat) beat(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, h.Interval)
	defer cancel()
	return h.Store.Record(ctx, system.Heartbeat{WorkerID: h.WorkerID, Version: h.Version, LastSeenAt: h.Now()})
}
