package reporting

import (
	"context"
	"time"

	"varyaa/api/internal/finance"
)

func (s *Service) participationMetrics(ctx context.Context, campaignID string) (ParticipationMetrics, error) {
	var m ParticipationMetrics
	err := s.pool.QueryRow(ctx, `
		SELECT
		  COUNT(*) FILTER (WHERE fp.state IN ('funded','selected') AND cp.lifecycle = 'active') AS funded,
		  COUNT(*) FILTER (WHERE fp.state = 'selected' AND cp.lifecycle = 'active') AS selected,
		  COUNT(*) FILTER (WHERE fp.state = 'funded' AND cp.lifecycle = 'active') AS pending_sel,
		  COUNT(*) FILTER (WHERE cp.lifecycle = 'pending_funding') AS pending_fund
		FROM campaign_participants cp
		LEFT JOIN funded_participations fp
		  ON fp.campaign_id = cp.campaign_id AND fp.recipient_id = cp.recipient_id
		 AND fp.state NOT IN ('superseded', 'settled', 'expired')
		WHERE cp.campaign_id = $1::uuid AND cp.lifecycle <> 'withdrawn'
	`, campaignID).Scan(&m.FundedCount, &m.SelectedCount, &m.PendingSelectionCount, &m.PendingFundingCount)
	if err != nil {
		return m, err
	}
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(DISTINCT go.recipient_id)
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		WHERE go.campaign_id = $1::uuid AND gs.needs_reselection AND go.committed_at IS NULL
	`, campaignID).Scan(&m.ReselectionRequiredCount)
	return m, nil
}

func (s *Service) deliveryMetrics(ctx context.Context, campaignID string) (DeliveryMetrics, error) {
	var m DeliveryMetrics
	err := s.pool.QueryRow(ctx, `
		SELECT
		  COUNT(*) AS orders,
		  COUNT(*) FILTER (WHERE go.status = 'delivered') AS delivered,
		  COUNT(*) FILTER (WHERE go.status <> 'delivered') AS open
		FROM gift_orders go
		JOIN funded_participations fp ON fp.id = go.funded_participation_id AND fp.state NOT IN ('superseded', 'settled')
		WHERE go.campaign_id = $1::uuid
	`, campaignID).Scan(&m.OrderCount, &m.DeliveredCount, &m.InProgressCount)
	return m, err
}

func (s *Service) unusedPrincipal(ctx context.Context, companyID, campaignID string) (int64, error) {
	var expired int64
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(entitlement_paise), 0) FROM funded_participations
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND state='expired'
	`, campaignID, companyID).Scan(&expired); err != nil {
		return 0, err
	}
	var historical int64
	err := s.pool.QueryRow(ctx, `
		SELECT gift_principal_paise FROM unused_calculations
		WHERE campaign_id=$1::uuid ORDER BY cutoff_at DESC LIMIT 1
	`, campaignID).Scan(&historical)
	if err == nil && historical > expired {
		return historical, nil
	}
	return expired, nil
}

func paymentStatusLabel(paid, outstanding int64) string {
	switch {
	case paid > 0 && outstanding == 0:
		return "paid"
	case paid > 0 && outstanding > 0:
		return "partial"
	case outstanding > 0:
		return "awaiting_payment"
	default:
		return "none"
	}
}

func invoiceStatusLabel(hasPaid bool, count int) string {
	if count > 0 {
		return "uploaded"
	}
	if hasPaid {
		return "awaiting_upload"
	}
	return "none"
}

func financeSlice(ctx context.Context, svc *finance.Service, campaignID string) (paid, outstanding int64, invoiceCount int, invoiceReady bool, err error) {
	row, err := svc.CampaignSummary(ctx, campaignID)
	if err != nil {
		return 0, 0, 0, false, err
	}
	return row.PaidPaise, row.OutstandingPaise, row.InvoiceCount, row.InvoiceReady, nil
}

func (s *Service) occasionOptions(ctx context.Context) ([]FilterOption, error) {
	rows, err := s.pool.Query(ctx, `SELECT id::text, name FROM occasions WHERE active ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FilterOption{}
	for rows.Next() {
		var item FilterOption
		if err := rows.Scan(&item.ID, &item.Label); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) upcomingOccasions(ctx context.Context) ([]UpcomingOccasion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, COALESCE(cutoff_on::text, '')
		FROM occasions
		WHERE active AND (cutoff_on IS NULL OR cutoff_on >= (now() AT TIME ZONE 'Asia/Kolkata')::date)
		ORDER BY cutoff_on NULLS LAST, name
		LIMIT 5
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UpcomingOccasion{}
	for rows.Next() {
		var item UpcomingOccasion
		if err := rows.Scan(&item.ID, &item.Name, &item.CutoffOn); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}