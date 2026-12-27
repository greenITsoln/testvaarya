package platform

import "errors"

var (
	ErrInvalid         = errors.New("invalid")
	ErrConflict        = errors.New("conflict")
	ErrNotFound        = errors.New("not found")
	ErrForbidden       = errors.New("forbidden")
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrRateLimited     = errors.New("rate limited")
)

// ValidationError is a caller mistake with safe field names.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation failed" }

func (e *ValidationError) FieldErrors() map[string]string {
	if e == nil {
		return nil
	}
	return e.Fields
}
