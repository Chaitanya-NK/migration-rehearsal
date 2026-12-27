package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/domain/rehearsal"
	"github.com/Chaitanya-NK/migration-rehearsal/internal/transport/httpapi/oas"
)

// keepAlive is short enough for the proxies between us and the browser, which
// close a connection that is silent for about a minute.
const keepAlive = 15 * time.Second

// WatchRehearsal implements GET /api/v1/rehearsals/{id}/events.
func (s server) WatchRehearsal(ctx context.Context, req oas.WatchRehearsalRequestObject) (oas.WatchRehearsalResponseObject, error) {
	stream := eventStream{ctx: ctx, deps: s.deps, id: req.Id.String()}
	if req.Params.LastEventID != nil {
		stream.after = *req.Params.LastEventID
	}
	return stream, nil
}

// eventStream is a response that goes on until the rehearsal is over.
type eventStream struct {
	ctx   context.Context //nolint:containedctx // the generated interface has no place for it
	deps  Deps
	id    string
	after int64
}

// VisitWatchRehearsalResponse writes the stream.
func (e eventStream) VisitWatchRehearsalResponse(w http.ResponseWriter) error {
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	go func() {
		select {
		case <-e.deps.Closing:
			cancel()
		case <-ctx.Done():
		}
	}()

	out := http.NewResponseController(w)
	started, last := false, time.Now()
	write := func(text string) error {
		if _, err := fmt.Fprint(w, text); err != nil {
			return fmt.Errorf("write to the stream: %w", err)
		}
		last = time.Now()
		if err := out.Flush(); err != nil {
			return fmt.Errorf("send the stream: %w", err)
		}
		return nil
	}
	status, err := e.deps.Rehearsals.Watch(ctx, who(ctx), e.id, e.after, func(events []rehearsal.Event) error {
		if !started {
			started = true
			// The server's read timeout would otherwise end the stream.
			if err := out.SetReadDeadline(time.Time{}); err != nil {
				return fmt.Errorf("prepare the stream: %w", err)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-store")
			if err := write(": hello\n\n"); err != nil {
				return err
			}
		}
		for _, event := range events {
			data, err := json.Marshal(event)
			if err != nil {
				return fmt.Errorf("write event: %w", err)
			}
			if err := write(fmt.Sprintf("id: %d\ndata: %s\n\n", event.ID, data)); err != nil {
				return err
			}
		}
		if time.Since(last) > keepAlive {
			return write(": still here\n\n")
		}
		return nil
	})
	if err != nil && !started {
		return err
	}
	if err != nil {
		// Too late for an error response. The browser connects again by itself.
		e.deps.Log.DebugContext(ctx, "live stream ended early", "error", err)
		return nil
	}
	data, err := json.Marshal(oas.RehearsalEnd{Status: oas.RehearsalStatus(status)})
	if err != nil {
		return fmt.Errorf("write end: %w", err)
	}
	return write(fmt.Sprintf("event: end\ndata: %s\n\n", data))
}
