package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

type fakeStore struct{ app.HeartbeatStore }

func (fakeStore) Latest(context.Context) (*system.Heartbeat, error) {
	return &system.Heartbeat{WorkerID: "w1", LastSeenAt: time.Now()}, nil
}

func newHandler(dbErr error) http.Handler { return newHandlerWithAuth(dbErr, Auth{}) }

func newHandlerWithAuth(dbErr error, auth Auth) http.Handler {
	log := slog.New(slog.DiscardHandler)
	return New(Deps{Auth: auth, Log: log, Database: fakeDB{dbErr}, System: app.SystemStatus{
		Database: fakeDB{dbErr}, Heartbeats: fakeStore{}, Now: time.Now, Log: log,
		Version: "test", StaleAfter: time.Minute, Timeout: time.Second,
	}})
}

func get(t *testing.T, h http.Handler, path string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if len(header) == 2 {
		req.Header.Set(header[0], header[1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSystemStatusIsAlways200(t *testing.T) {
	for want, dbErr := range map[oas.ComponentState]error{"up": nil, "down": errors.New("refused")} {
		rec := get(t, newHandler(dbErr), "/api/v1/system")
		var got oas.SystemStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK || got.State != want || len(got.Components) != 3 {
			t.Fatalf("status %d, body %+v; want 200 and state %q", rec.Code, got, want)
		}
	}
}

func TestSystemStatusNamesTheBuild(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	status := app.SystemStatus{
		Database: fakeDB{}, Heartbeats: fakeStore{}, Now: time.Now, Log: log, StaleAfter: time.Minute, Timeout: time.Second,
		Version: "v0.2.0", Commit: "0123456789abcdef", Build: "7", BuiltAt: "2026-12-30T12:00:00Z",
	}
	rec := get(t, New(Deps{Log: log, Database: fakeDB{}, System: status}), "/api/v1/system")
	var got oas.SystemStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != "v0.2.0" || got.Commit == nil || *got.Commit != "0123456789abcdef" ||
		got.Build == nil || *got.Build != "7" || got.BuiltAt == nil || *got.BuiltAt != "2026-12-30T12:00:00Z" {
		t.Fatalf("body %s; want the version, commit, build and build time", rec.Body.String())
	}

	// A local build has only a version, and the JSON leaves the rest out.
	rec = get(t, newHandler(nil), "/api/v1/system")
	if body := rec.Body.String(); strings.Contains(body, "commit") || strings.Contains(body, "builtAt") {
		t.Fatalf("body %s; want no commit or build time outside a release build", body)
	}
}

func TestProbes(t *testing.T) {
	down := errors.New("connect to 10.0.0.5 failed")
	if rec := get(t, newHandler(down), "/healthz"); rec.Code != http.StatusNoContent {
		t.Fatalf("healthz = %d; it must not depend on the database", rec.Code)
	}
	rec := get(t, newHandler(down), "/readyz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz = %d, want 503", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Fatal("the response leaked a private detail")
	}
}

func TestUnknownRouteReturnsAProblem(t *testing.T) {
	rec := get(t, newHandler(nil), "/nope", requestIDHeader, "caller-id-123")
	var p oas.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotFound || p.Code != "route_not_found" || p.RequestId != "caller-id-123" {
		t.Fatalf("got %d %+v", rec.Code, p)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestBadRequestIDIsReplaced(t *testing.T) {
	rec := get(t, newHandler(nil), "/healthz", requestIDHeader, "bad id\" injected")
	if got := rec.Header().Get(requestIDHeader); !safeRequestID.MatchString(got) {
		t.Fatalf("request ID = %q", got)
	}
}

func TestPanicBecomesAProblem(t *testing.T) {
	h := requestID(recoverPanics(slog.New(slog.DiscardHandler))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	})))
	rec := get(t, h, "/")
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
