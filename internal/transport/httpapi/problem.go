package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/logging"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

var statusByKind = map[apperr.Kind]int{
	apperr.KindInternal:     http.StatusInternalServerError,
	apperr.KindInvalid:      http.StatusBadRequest,
	apperr.KindNotFound:     http.StatusNotFound,
	apperr.KindConflict:     http.StatusConflict,
	apperr.KindForbidden:    http.StatusForbidden,
	apperr.KindUnauthorized: http.StatusUnauthorized,
	apperr.KindUnavailable:  http.StatusServiceUnavailable,
}

// writeProblem is the only place where an error becomes an HTTP response.
func writeProblem(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	e := apperr.From(err)
	status := statusByKind[e.Kind]
	if status >= http.StatusInternalServerError {
		log.ErrorContext(r.Context(), "request failed", "code", e.Code, "error", err)
	}
	message := e.Message
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	body := oas.Problem{
		Type: "about:blank", Title: http.StatusText(status), Status: status,
		Code: e.Code, Detail: &message, RequestId: logging.RequestID(r.Context()),
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.DebugContext(r.Context(), "client left before the error was sent", "error", err)
	}
}
