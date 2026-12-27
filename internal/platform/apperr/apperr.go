// Package apperr is the single error model shared by every service.
//
// Code below the transport layer returns these errors, and the transport layer
// maps each Kind to a status code in exactly one place.
package apperr

import (
	"errors"
	"fmt"
)

// Kind says what went wrong in terms a caller can act on.
type Kind int

// The kinds of failure a caller can tell apart.
const (
	KindInternal Kind = iota
	KindInvalid
	KindNotFound
	KindConflict
	KindForbidden
	KindUnauthorized // nobody is signed in
	KindUnavailable
)

// Error carries a safe public message and, separately, the private cause.
type Error struct {
	Kind    Kind
	Code    string // stable identifier, such as "rehearsal_not_found"
	Message string // safe to show to a user
	Err     error  // private cause; logged, never returned to a client
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *Error) Unwrap() error { return e.Err }

// New returns an Error with no underlying cause.
func New(kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message}
}

// Wrap returns an Error that keeps err as its private cause.
func Wrap(err error, kind Kind, code, message string) *Error {
	return &Error{Kind: kind, Code: code, Message: message, Err: err}
}

// From finds the Error in err's chain. Anything unknown becomes an internal
// error with a generic message, so private details never leak by accident.
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return Wrap(err, KindInternal, "internal", "Something went wrong on our side.")
}
