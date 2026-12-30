// Package system holds the rules for judging whether the service is healthy.
package system

import (
	"fmt"
	"time"
)

// State is the health of one component or of the whole service.
type State string

// The possible states, from best to worst.
const (
	Up       State = "up"
	Degraded State = "degraded"
	Down     State = "down"
)

// Name identifies a component.
type Name string

// The components that make up the service.
const (
	API      Name = "api"
	Database Name = "database"
	Worker   Name = "worker"
)

// Heartbeat is the last sign of life from a worker.
type Heartbeat struct {
	WorkerID   string
	Version    string
	LastSeenAt time.Time
}

// Component is the health of one part of the service.
type Component struct {
	Name       Name
	State      State
	Detail     string
	LastSeenAt time.Time // zero when it does not apply
}

// Status is the health of the whole service at one moment.
type Status struct {
	Version    string
	Commit     string // empty outside a release build
	Build      string
	BuiltAt    string
	CheckedAt  time.Time
	Components []Component
}

// State is down when the database is down, because nothing works without it.
// Any other problem only degrades the service.
func (s Status) State() State {
	overall := Up
	for _, c := range s.Components {
		if c.State == Up {
			continue
		}
		if c.Name == Database && c.State == Down {
			return Down
		}
		overall = Degraded
	}
	return overall
}

// JudgeWorker decides whether a worker is alive. A nil heartbeat means that no
// worker has ever reported.
func JudgeWorker(hb *Heartbeat, now time.Time, staleAfter time.Duration) Component {
	if hb == nil {
		return Component{Name: Worker, State: Down, Detail: "No worker has reported yet."}
	}
	c := Component{Name: Worker, State: Up, Detail: "Ready to run rehearsals.", LastSeenAt: hb.LastSeenAt}
	if age := now.Sub(hb.LastSeenAt); age > staleAfter {
		c.State = Down
		c.Detail = fmt.Sprintf("Last reported %s ago.", age.Round(time.Second))
	}
	return c
}
