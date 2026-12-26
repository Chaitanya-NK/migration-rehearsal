package apperr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Chaitanya-NK/migration-rehearsal/internal/platform/apperr"
)

func TestFromKeepsKnownErrors(t *testing.T) {
	original := apperr.New(apperr.KindNotFound, "project_not_found", "That project does not exist.")
	got := apperr.From(fmt.Errorf("loading project: %w", original))
	if got != original {
		t.Fatalf("From() = %v, want the original error", got)
	}
}

func TestFromHidesUnknownErrors(t *testing.T) {
	cause := errors.New("dial tcp 10.0.0.5:5432: password authentication failed")
	got := apperr.From(cause)
	if got.Kind != apperr.KindInternal || got.Code != "internal" {
		t.Fatalf("From() = %+v, want an internal error", got)
	}
	if got.Message == cause.Error() {
		t.Fatal("the private cause leaked into the public message")
	}
	if !errors.Is(got, cause) {
		t.Fatal("the cause must stay available for logging")
	}
}
