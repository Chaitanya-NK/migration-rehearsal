package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/adapters/postgres/dbgen"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

// Heartbeats implements app.HeartbeatStore.
type Heartbeats struct{ q *dbgen.Queries }

// NewHeartbeats returns a store that uses db, which may be a pool or a transaction.
func NewHeartbeats(db dbgen.DBTX) Heartbeats { return Heartbeats{q: dbgen.New(db)} }

// Record saves a worker's latest sign of life.
func (h Heartbeats) Record(ctx context.Context, hb system.Heartbeat) error {
	err := h.q.RecordHeartbeat(ctx, dbgen.RecordHeartbeatParams{
		WorkerID: hb.WorkerID, Version: hb.Version, LastSeenAt: hb.LastSeenAt,
	})
	if err != nil {
		return fmt.Errorf("record heartbeat: %w", err)
	}
	return nil
}

// Latest returns the most recent heartbeat, or nil when there is none.
func (h Heartbeats) Latest(ctx context.Context) (*system.Heartbeat, error) {
	row, err := h.q.LatestHeartbeat(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // "no worker yet" is a normal answer, documented on the port
	}
	if err != nil {
		return nil, fmt.Errorf("read latest heartbeat: %w", err)
	}
	return &system.Heartbeat{WorkerID: row.WorkerID, Version: row.Version, LastSeenAt: row.LastSeenAt}, nil
}

// DeleteBefore forgets workers last seen before t.
func (h Heartbeats) DeleteBefore(ctx context.Context, t time.Time) (int64, error) {
	n, err := h.q.DeleteHeartbeatsBefore(ctx, t)
	if err != nil {
		return 0, fmt.Errorf("delete old heartbeats: %w", err)
	}
	return n, nil
}
