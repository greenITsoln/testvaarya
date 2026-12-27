package campaign

import "varyaa/api/internal/platform"

var (
	errStale  = staleError{}
	errLocked = lockedError{}
)

// ErrStale is a draft update that used an old record version.
var ErrStale = errStale

// ErrLocked is a mutation of a campaign that is no longer a draft.
var ErrLocked = errLocked

type staleError struct{}

func (staleError) Error() string { return "stale campaign version" }

func (staleError) Unwrap() error { return platform.ErrConflict }

type lockedError struct{}

func (lockedError) Error() string { return "campaign is locked" }

func (lockedError) Unwrap() error { return platform.ErrConflict }

func invalid(fields map[string]string) error {
	if len(fields) == 0 {
		return nil
	}
	return &platform.ValidationError{Fields: fields}
}
