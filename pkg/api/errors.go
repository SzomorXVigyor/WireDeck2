package api

import (
	"errors"
	"fmt"
)

// ValidationError marks an error as safe to return to API clients as a 4xx validation failure.
// Any error that is NOT a recognized domain sentinel or ValidationError is logged server-side
// and returned to the client as a generic 500 Internal Server Error.
type ValidationError struct {
	msg string
	err error
}

func (e *ValidationError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	if e.err != nil {
		return e.err.Error()
	}
	return "validation error"
}

func (e *ValidationError) Unwrap() error {
	return e.err
}

// NewValidationError creates a client-safe validation error with message msg.
func NewValidationError(msg string) error {
	return &ValidationError{msg: msg}
}

// ValidationErrorf formats a client-safe validation error.
func ValidationErrorf(format string, args ...any) error {
	return &ValidationError{msg: fmt.Sprintf(format, args...)}
}

// WrapValidationError marks an existing user-facing validation error (e.g. from pkg/wireguard)
// as safe to surface as 422 while preserving errors.Is / errors.As unwrapping.
func WrapValidationError(err error) error {
	if err == nil {
		return nil
	}
	return &ValidationError{err: err}
}

// IsValidationError reports whether err wraps a *ValidationError.
func IsValidationError(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}
