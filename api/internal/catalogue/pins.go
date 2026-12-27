package catalogue

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/area"
)

// Pins is the database-backed service area used by company offices.
// An empty active list is unconfigured. It does not invent approved PINs.
type Pins struct {
	Pool *pgxpool.Pool
}

func (p Pins) Allows(ctx context.Context, pin string) (bool, error) {
	if p.Pool == nil {
		return false, area.ErrUnconfigured
	}
	var count int
	if err := p.Pool.QueryRow(ctx, `SELECT count(*) FROM service_pins WHERE active`).Scan(&count); err != nil {
		return false, err
	}
	if count == 0 {
		return false, area.ErrUnconfigured
	}
	var active bool
	err := p.Pool.QueryRow(ctx, `SELECT active FROM service_pins WHERE pin = $1`, pin).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}

// Policy adapts Pins to the Phase 07 area.Policy interface.
type Policy struct {
	Pins Pins
}

func (p Policy) Allows(pin string) (bool, error) {
	return p.Pins.Allows(context.Background(), pin)
}
