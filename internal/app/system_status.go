package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

// SystemStatus reports the health of every component.
type SystemStatus struct {
	Database   Pinger
	Heartbeats HeartbeatStore
	Now        Clock
	Log        *slog.Logger
	Version    string
	Commit     string
	Build      string
	BuiltAt    string
	StaleAfter time.Duration
	Timeout    time.Duration
}

// Get never fails. A component that cannot be checked is reported as down.
func (s SystemStatus) Get(ctx context.Context) system.Status {
	ctx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()

	database := system.Component{Name: system.Database, State: system.Up, Detail: "Accepting queries."}
	worker := system.Component{Name: system.Worker, State: system.Degraded, Detail: "Unknown while the database is down."}

	if err := s.Database.Ping(ctx); err != nil {
		s.Log.WarnContext(ctx, "database check failed", "error", err)
		database.State, database.Detail = system.Down, "Not answering."
	} else if hb, err := s.Heartbeats.Latest(ctx); err != nil {
		s.Log.WarnContext(ctx, "worker check failed", "error", err)
		worker.Detail = "Could not read the last report."
	} else {
		worker = system.JudgeWorker(hb, s.Now(), s.StaleAfter)
	}

	return system.Status{
		Version:   s.Version,
		Commit:    s.Commit,
		Build:     s.Build,
		BuiltAt:   s.BuiltAt,
		CheckedAt: s.Now(),
		Components: []system.Component{
			{Name: system.API, State: system.Up, Detail: "Answering requests."},
			database,
			worker,
		},
	}
}
