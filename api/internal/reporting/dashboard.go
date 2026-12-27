package reporting

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// CompanyDashboard returns database-backed HR metrics for one company.
func (s *Service) CompanyDashboard(ctx context.Context, userID, companyID string, query ListQuery) (CompanyDashboard, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return CompanyDashboard{}, err
	}
	page, pageSize := pageBounds(query.Page, query.PageSize)
	filter, err := buildCampaignFilter(companyID, query, s.now())
	if err != nil {
		return CompanyDashboard{}, err
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) `+filter.where, filter.args...).Scan(&total); err != nil {
		return CompanyDashboard{}, err
	}
	totals, err := s.dashboardTotals(ctx, companyID, filter)
	if err != nil {
		return CompanyDashboard{}, err
	}
	listArgs := append([]any{}, filter.args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	limitPos := len(filter.args) + 1
	offsetPos := len(filter.args) + 2
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT c.id::text, c.public_ref, c.name, c.status, o.name, c.updated_at, c.unclaimed_preference, c.selection_deadline
		%s
		ORDER BY c.updated_at DESC
		LIMIT $%d OFFSET $%d`, filter.where, limitPos, offsetPos), listArgs...)
	if err != nil {
		return CompanyDashboard{}, err
	}
	defer rows.Close()
	campaigns := []CampaignDashboardRow{}
	for rows.Next() {
		row, err := s.scanCampaignRow(ctx, rows, companyID)
		if err != nil {
			return CompanyDashboard{}, err
		}
		campaigns = append(campaigns, row)
	}
	if err := rows.Err(); err != nil {
		return CompanyDashboard{}, err
	}
	occasions, err := s.occasionOptions(ctx)
	if err != nil {
		return CompanyDashboard{}, err
	}
	upcoming, err := s.upcomingOccasions(ctx)
	if err != nil {
		return CompanyDashboard{}, err
	}
	pending, needsAttention := s.hrPendingActions(ctx, companyID, totals)
	statusLine := hrStatusLine(totals, needsAttention)
	return CompanyDashboard{
		CompanyID:         companyID,
		Totals:            totals,
		StatusLine:        statusLine,
		NeedsAttention:    needsAttention,
		PendingActions:    pending,
		UpcomingOccasions: upcoming,
		Campaigns:         campaigns,
		Page:              page,
		PageSize:          pageSize,
		Total:             total,
		OccasionOptions:   occasions,
	}, nil
}

func (s *Service) scanCampaignRow(ctx context.Context, rows pgx.Rows, companyID string) (CampaignDashboardRow, error) {
	var row CampaignDashboardRow
	var updated time.Time
	var deadline *time.Time
	if err := rows.Scan(&row.CampaignID, &row.PublicRef, &row.Name, &row.Status, &row.OccasionName, &updated, &row.UnclaimedPreference, &deadline); err != nil {
		return row, err
	}
	row.UpdatedAt = formatTime(updated)
	if deadline != nil {
		row.SelectionDeadline = formatTime(*deadline)
	}
	paid, outstanding, invoiceCount, invoiceReady, err := financeSlice(ctx, s.finance, row.CampaignID)
	if err != nil {
		return row, err
	}
	row.PaidPaise = paid
	row.OutstandingPaise = outstanding
	row.InvoiceCount = invoiceCount
	row.InvoiceReady = invoiceReady
	row.PaymentStatus = paymentStatusLabel(paid, outstanding)
	row.InvoiceStatus = invoiceStatusLabel(paid > 0, invoiceCount)
	row.Participation, err = s.participationMetrics(ctx, row.CampaignID)
	if err != nil {
		return row, err
	}
	row.Delivery, err = s.deliveryMetrics(ctx, row.CampaignID)
	if err != nil {
		return row, err
	}
	row.UnusedPrincipalPaise, err = s.unusedPrincipal(ctx, companyID, row.CampaignID)
	if err != nil {
		return row, err
	}
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM support_issues
		WHERE campaign_id=$1::uuid AND status IN ('open','in_progress')
	`, row.CampaignID).Scan(&row.OpenIssueCount)
	return row, err
}

func (s *Service) dashboardTotals(ctx context.Context, companyID string, filter campaignFilter) (DashboardTotals, error) {
	var totals DashboardTotals
	err := s.pool.QueryRow(ctx, `SELECT count(*) `+filter.where, filter.args...).Scan(&totals.CampaignCount)
	if err != nil {
		return totals, err
	}
	idRows, err := s.pool.Query(ctx, `SELECT c.id::text `+filter.where, filter.args...)
	if err != nil {
		return totals, err
	}
	defer idRows.Close()
	var ids []string
	for idRows.Next() {
		var id string
		if err := idRows.Scan(&id); err != nil {
			return totals, err
		}
		ids = append(ids, id)
	}
	if err := idRows.Err(); err != nil {
		return totals, err
	}
	for _, id := range ids {
		part, err := s.participationMetrics(ctx, id)
		if err != nil {
			return totals, err
		}
		totals.FundedParticipants += part.FundedCount
		totals.SelectedRecipients += part.SelectedCount
		totals.PendingRecipients += part.PendingSelectionCount
		totals.ReselectionRequired += part.ReselectionRequiredCount
		del, err := s.deliveryMetrics(ctx, id)
		if err != nil {
			return totals, err
		}
		totals.OrderCount += del.OrderCount
		totals.DeliveredCount += del.DeliveredCount
		paid, outstanding, invoiceCount, invoiceReady, err := financeSlice(ctx, s.finance, id)
		if err != nil {
			return totals, err
		}
		totals.PaidPaise += paid
		totals.OutstandingPaise += outstanding
		if invoiceReady {
			totals.InvoiceReadyCount++
		}
		_ = invoiceCount
		unused, err := s.unusedPrincipal(ctx, companyID, id)
		if err != nil {
			return totals, err
		}
		totals.UnusedPrincipalPaise += unused
	}
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM support_issues
		WHERE company_id=$1::uuid AND status IN ('open','in_progress')
	`, companyID).Scan(&totals.OpenIssueCount)
	return totals, nil
}

func hrStatusLine(totals DashboardTotals, needsAttention bool) string {
	if needsAttention {
		return "Needs your attention — finish payment or complete your in-progress campaign."
	}
	if totals.FundedParticipants > 0 && totals.SelectedRecipients >= totals.FundedParticipants {
		return fmt.Sprintf("All %d gifts chosen. We're preparing your order.", totals.FundedParticipants)
	}
	if totals.FundedParticipants > 0 && totals.SelectedRecipients > 0 {
		return fmt.Sprintf("%d of %d have chosen. Varyaa will remind the rest before the deadline.", totals.SelectedRecipients, totals.FundedParticipants)
	}
	return "Nothing needed from you"
}

func (s *Service) hrPendingActions(ctx context.Context, companyID string, totals DashboardTotals) ([]PendingAction, bool) {
	pending := []PendingAction{}
	needs := totals.OutstandingPaise > 0 || totals.ReselectionRequired > 0
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, public_ref, name, status FROM campaigns
		WHERE company_id=$1::uuid AND status IN ('awaiting_payment','draft')
		ORDER BY updated_at DESC LIMIT 10
	`, companyID)
	if err != nil {
		return pending, needs
	}
	defer rows.Close()
	for rows.Next() {
		var id, ref, name, status string
		if err := rows.Scan(&id, &ref, &name, &status); err != nil {
			return pending, needs
		}
		switch status {
		case "awaiting_payment":
			needs = true
			pending = append(pending, PendingAction{
				Kind: "payment", Label: "Complete payment for " + name, Href: "/app/workspace/campaigns/" + id, CampaignID: id,
			})
		case "draft":
			needs = true
			pending = append(pending, PendingAction{
				Kind: "draft", Label: "Resume draft " + ref, Href: "/app/workspace/campaigns/" + id, CampaignID: id,
			})
		}
	}
	return pending, needs
}