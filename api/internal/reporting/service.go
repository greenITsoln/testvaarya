package reporting

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/finance"
	"varyaa/api/internal/platform"
)

// Service aggregates dashboards, reports and exports.
type Service struct {
	pool    *pgxpool.Pool
	finance *finance.Service
	now     func() time.Time
}

// New builds a reporting service.
func New(pool *pgxpool.Pool, financeSvc *finance.Service, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, finance: financeSvc, now: now}
}

func (s *Service) requireCompany(ctx context.Context, userID, companyID string) error {
	var role, status string
	err := s.pool.QueryRow(ctx, `SELECT role, status FROM memberships WHERE company_id=$1::uuid AND user_id=$2::uuid`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	switch role {
	case "owner", "hr_manager", "viewer", "finance_payer":
		return nil
	default:
		return platform.ErrForbidden
	}
}

func (s *Service) requireAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id=$1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}