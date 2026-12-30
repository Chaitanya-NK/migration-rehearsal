// Package httpapi serves the REST API described by api/openapi.yaml.
package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/app"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/system"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

const (
	livePath  = "/healthz"
	readyPath = "/readyz"
)

// Deps are the use cases that the handlers call.
type Deps struct {
	Log        *slog.Logger
	Database   app.Pinger
	System     app.SystemStatus
	Rehearsals app.Rehearsals
	Projects   app.Projects
	// Repositories connects projects to GitHub.
	Repositories app.Repositories
	Teams        app.Teams
	Audit        app.Audit
	Auth         Auth
	// Closing is closed when the server stops, which ends the live streams.
	Closing <-chan struct{}
}

type server struct{ deps Deps }

var _ oas.StrictServerInterface = server{}

// New returns the complete HTTP handler.
func New(deps Deps) http.Handler {
	fail := func(w http.ResponseWriter, r *http.Request, err error) { writeProblem(w, r, deps.Log, err) }
	badRequest := func(w http.ResponseWriter, r *http.Request, err error) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, r, apperr.Wrap(err, apperr.KindInvalid, "request_too_large", fmt.Sprintf("Send at most %d MB.", tooLarge.Limit>>20)))
			return
		}
		fail(w, r, apperr.Wrap(err, apperr.KindInvalid, "invalid_request", "The request is not valid."))
	}

	r := chi.NewRouter()
	r.Use(requestID, accessLog(deps.Log), recoverPanics(deps.Log), securityHeaders, sameOrigin(fail), limitBody)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		fail(w, r, apperr.New(apperr.KindNotFound, "route_not_found", "There is nothing at this address."))
	})

	// Liveness only says that the process runs. Readiness also needs the database.
	r.Get(livePath, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	r.Get(readyPath, func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := deps.Database.Ping(ctx); err != nil {
			fail(w, r, apperr.Wrap(err, apperr.KindUnavailable, "database_unavailable", "The database is not answering."))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	// These two are for browsers and not for programs, so they are not in the contract.
	if deps.Auth.GitHub != nil {
		r.Get(gitHubStart, deps.Auth.startGitHub)
		r.Get(gitHubCallback, func(w http.ResponseWriter, r *http.Request) {
			if err := deps.Auth.finishGitHub(w, r); err != nil {
				deps.Log.ErrorContext(r.Context(), "sign-in failed", "error", err)
			}
		})
	}

	strict := oas.NewStrictHandlerWithOptions(server{deps}, []oas.StrictMiddlewareFunc{deps.Auth.requireAccount}, oas.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: badRequest, ResponseErrorHandlerFunc: fail,
	})
	return oas.HandlerWithOptions(strict, oas.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: badRequest})
}

func isProbe(path string) bool { return path == livePath || path == readyPath }

// GetSystemStatus implements GET /api/v1/system.
func (s server) GetSystemStatus(ctx context.Context, _ oas.GetSystemStatusRequestObject) (oas.GetSystemStatusResponseObject, error) {
	status := s.deps.System.Get(ctx)
	out := oas.GetSystemStatus200JSONResponse{
		State: oas.ComponentState(status.State()), Version: status.Version, CheckedAt: status.CheckedAt,
		Components: make([]oas.SystemComponent, 0, len(status.Components)),
		Commit:     optional(status.Commit), Build: optional(status.Build), BuiltAt: optional(status.BuiltAt),
	}
	for _, c := range status.Components {
		out.Components = append(out.Components, toComponent(c))
	}
	return out, nil
}

// optional is nil for an empty value, so the JSON leaves it out.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func toComponent(c system.Component) oas.SystemComponent {
	out := oas.SystemComponent{Name: oas.ComponentName(c.Name), State: oas.ComponentState(c.State), Detail: c.Detail}
	if !c.LastSeenAt.IsZero() {
		out.LastSeenAt = &c.LastSeenAt
	}
	return out
}
