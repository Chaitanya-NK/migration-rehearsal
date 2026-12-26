package system_test

import (
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

func TestStatusState(t *testing.T) {
	c := func(n system.Name, s system.State) system.Component { return system.Component{Name: n, State: s} }
	tests := map[string]struct {
		components []system.Component
		want       system.State
	}{
		"all up":        {[]system.Component{c(system.API, system.Up), c(system.Database, system.Up), c(system.Worker, system.Up)}, system.Up},
		"worker down":   {[]system.Component{c(system.Database, system.Up), c(system.Worker, system.Down)}, system.Degraded},
		"database down": {[]system.Component{c(system.Worker, system.Down), c(system.Database, system.Down)}, system.Down},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := (system.Status{Components: tc.components}).State(); got != tc.want {
				t.Fatalf("State() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestJudgeWorker(t *testing.T) {
	now := time.Date(2026, 12, 25, 21, 0, 0, 0, time.UTC)
	const stale = 20 * time.Second
	seen := func(ago time.Duration) *system.Heartbeat { return &system.Heartbeat{LastSeenAt: now.Add(-ago)} }
	tests := map[string]struct {
		hb   *system.Heartbeat
		want system.State
	}{
		"never reported":       {nil, system.Down},
		"fresh":                {seen(3 * time.Second), system.Up},
		"exactly at the limit": {seen(stale), system.Up},
		"stale":                {seen(stale + time.Second), system.Down},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := system.JudgeWorker(tc.hb, now, stale); got.State != tc.want {
				t.Fatalf("JudgeWorker() = %q, want %q", got.State, tc.want)
			}
		})
	}
}
