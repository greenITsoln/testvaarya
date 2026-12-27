package area

import "strings"

// Policy decides whether a PIN is inside the configured delivery area.
// Phase 08 replaces the fixture with an administered list.
type Policy interface {
	Allows(pin string) (bool, error)
}

// Fixture is an explicit local list. It is not a client-approved production area.
type Fixture struct {
	Pins map[string]struct{}
}

func NewFixture(pins []string) Fixture {
	set := map[string]struct{}{}
	for _, pin := range pins {
		pin = strings.TrimSpace(pin)
		if pin != "" {
			set[pin] = struct{}{}
		}
	}
	return Fixture{Pins: set}
}

func (f Fixture) Allows(pin string) (bool, error) {
	_, ok := f.Pins[strings.TrimSpace(pin)]
	return ok, nil
}

// Unconfigured rejects every PIN. Production uses this until an approved list exists.
type Unconfigured struct{}

func (Unconfigured) Allows(string) (bool, error) {
	return false, ErrUnconfigured
}

// ErrUnconfigured means no approved service area is configured.
var ErrUnconfigured = errUnconfigured{}

type errUnconfigured struct{}

func (errUnconfigured) Error() string { return "service area is not configured" }
