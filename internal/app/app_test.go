package app_test

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
)

var now = time.Date(2026, 12, 25, 21, 0, 0, 0, time.UTC)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

type fakeStore struct {
	mu     sync.Mutex
	latest *system.Heartbeat
	err    error
	calls  int
}

func (f *fakeStore) Record(_ context.Context, hb system.Heartbeat) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.calls == 1 && f.err != nil {
		return f.err
	}
	f.latest = &hb
	return nil
}

func (f *fakeStore) Latest(context.Context) (*system.Heartbeat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.latest, f.err
}

func (f *fakeStore) DeleteBefore(context.Context, time.Time) (int64, error) { return 0, nil }

func TestSystemStatus(t *testing.T) {
	broken := errors.New("broken")
	tests := map[string]struct {
		db    fakeDB
		store *fakeStore
		want  system.State
	}{
		"healthy":           {fakeDB{}, &fakeStore{latest: &system.Heartbeat{LastSeenAt: now}}, system.Up},
		"no worker":         {fakeDB{}, &fakeStore{}, system.Degraded},
		"worker unreadable": {fakeDB{}, &fakeStore{err: broken}, system.Degraded},
		"database is down":  {fakeDB{err: broken}, &fakeStore{}, system.Down},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := app.SystemStatus{
				Database: tc.db, Heartbeats: tc.store, Now: func() time.Time { return now },
				Log: slog.New(slog.DiscardHandler), StaleAfter: time.Minute, Timeout: time.Second,
			}.Get(t.Context())
			if got.State() != tc.want {
				t.Fatalf("State() = %q, want %q; components: %+v", got.State(), tc.want, got.Components)
			}
		})
	}
}

func TestHeartbeatRecoversFromAFailure(t *testing.T) {
	store := &fakeStore{err: errors.New("database restarting")}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- app.Heartbeat{
			Store: store, Now: time.Now, Log: slog.New(slog.DiscardHandler),
			WorkerID: "w1", Version: "test", Interval: 5 * time.Millisecond,
		}.Run(ctx)
	}()
	for {
		store.mu.Lock()
		ok := store.latest != nil && store.latest.WorkerID == "w1"
		store.mu.Unlock()
		if ok {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("the worker never recovered")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run() = %v, want nil after a normal stop", err)
	}
}
