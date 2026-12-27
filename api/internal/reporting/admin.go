package reporting

import (
	"context"
	"fmt"
	"strings"
	"time"

	"varyaa/api/internal/platform"
)

// AdminOverview returns the operational admin dashboard.
func (s *Service) AdminOverview(ctx context.Context, adminID string, query AdminOverviewQuery) (AdminOverview, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AdminOverview{}, err
	}
	page, pageSize := pageBounds(query.Page, query.PageSize)
	summary, err := s.adminSummary(ctx)
	if err != nil {
		return AdminOverview{}, err
	}
	companies, err := s.adminCompanies(ctx)
	if err != nil {
		return AdminOverview{}, err
	}
	campaigns, total, err := s.adminCampaigns(ctx, query, page, pageSize)
	if err != nil {
		return AdminOverview{}, err
	}
	recent, err := s.recentAudit(ctx, 15)
	if err != nil {
		return AdminOverview{}, err
	}
	pending := s.adminPending(summary)
	return AdminOverview{
		Summary:        summary,
		Companies:      companies,
		Campaigns:      campaigns,
		PendingActions: pending,
		RecentActivity: recent,
		Page:           page,
		PageSize:       pageSize,
		TotalCampaigns: total,
	}, nil
}

func (s *Service) adminSummary(ctx context.Context) (AdminSummary, error) {
	var out AdminSummary
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM companies WHERE status='active'`).Scan(&out.CompanyCount)
	if err != nil {
		return out, err
	}
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM campaigns WHERE status NOT IN ('draft','cancelled')`).Scan(&out.SubmittedCampaignCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT count(DISTINCT c.id) FROM campaigns c
		WHERE EXISTS (SELECT 1 FROM ledger_entries l WHERE l.campaign_id=c.id)
	`).Scan(&out.PaidCampaignCount)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM enquiries WHERE status IN ('new','in_progress')`).Scan(&out.OpenEnquiryCount)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM operational_exceptions WHERE status='open'`).Scan(&out.OpenExceptionCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM funded_participations fp
		WHERE fp.state='funded'
		  AND EXISTS (SELECT 1 FROM campaigns c WHERE c.id=fp.campaign_id AND c.status='live')
	`).Scan(&out.PendingSelectionCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM campaigns c
		WHERE EXISTS (SELECT 1 FROM ledger_entries l WHERE l.campaign_id=c.id)
		  AND NOT EXISTS (SELECT 1 FROM tax_invoices t WHERE t.campaign_id=c.id)
	`).Scan(&out.PaidNoInvoiceCount)
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM support_issues WHERE status IN ('open','in_progress')`).Scan(&out.OpenIssueCount)
	return out, nil
}

func (s *Service) adminCompanies(ctx context.Context) ([]AdminCompanyRow, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT co.id::text, co.display_name, COALESCE(u.display_name,''), COALESCE(u.email,''),
		  COALESCE(co.gstin,''), COALESCE(co.admin_notes,''),
		  (SELECT count(*) FROM campaigns c WHERE c.company_id=co.id AND c.status <> 'draft'),
		  COALESCE((SELECT SUM(l.amount_paise) FROM ledger_entries l JOIN campaigns c ON c.id=l.campaign_id WHERE c.company_id=co.id),0),
		  GREATEST(co.updated_at, COALESCE((SELECT max(c.updated_at) FROM campaigns c WHERE c.company_id=co.id), co.updated_at))
		FROM companies co
		LEFT JOIN users u ON u.id = co.hr_user_id
		WHERE co.status='active'
		ORDER BY co.display_name
		LIMIT 200
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminCompanyRow{}
	for rows.Next() {
		var row AdminCompanyRow
		var last time.Time
		if err := rows.Scan(&row.CompanyID, &row.CompanyName, &row.HRName, &row.HRContact, &row.GSTIN, &row.AdminNotes,
			&row.CampaignCount, &row.TotalPaidPaise, &last); err != nil {
			return nil, err
		}
		row.LastActivity = formatTime(last)
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Service) adminCampaigns(ctx context.Context, query AdminOverviewQuery, page, pageSize int) ([]AdminCampaignRow, int, error) {
	parts := []string{"WHERE c.status NOT IN ('draft')"}
	args := []any{}
	next := 1
	add := func(sql string, val any) {
		parts = append(parts, fmt.Sprintf(sql, next))
		args = append(args, val)
		next++
	}
	if query.CompanyID != "" {
		add(" AND c.company_id = $%d::uuid", query.CompanyID)
	}
	if strings.TrimSpace(query.Search) != "" {
		q := likeSafe(query.Search)
		parts = append(parts, fmt.Sprintf(` AND (c.name ILIKE '%%' || $%d || '%%' ESCAPE '\' OR c.public_ref ILIKE '%%' || $%d || '%%' ESCAPE '\' OR co.display_name ILIKE '%%' || $%d || '%%' ESCAPE '\')`, next, next, next))
		args = append(args, q)
		next++
	}
	if query.PaidNoInvoice {
		parts = append(parts, ` AND EXISTS (SELECT 1 FROM ledger_entries l WHERE l.campaign_id=c.id)`)
		parts = append(parts, ` AND NOT EXISTS (SELECT 1 FROM tax_invoices t WHERE t.campaign_id=c.id)`)
	}
	where := strings.Join(parts, " ")
	var total int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM campaigns c JOIN companies co ON co.id=c.company_id `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, pageSize, (page-1)*pageSize)
	limitPos := len(args) + 1
	offsetPos := len(args) + 2
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT c.id::text, c.public_ref, c.name, c.status, c.company_id::text, co.display_name, c.selection_deadline
		FROM campaigns c JOIN companies co ON co.id=c.company_id
		%s ORDER BY c.updated_at DESC LIMIT $%d OFFSET $%d`, where, limitPos, offsetPos), listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AdminCampaignRow{}
	for rows.Next() {
		var row AdminCampaignRow
		var deadline *time.Time
		if err := rows.Scan(&row.CampaignID, &row.CampaignRef, &row.CampaignName, &row.CampaignStatus, &row.CompanyID, &row.CompanyName, &deadline); err != nil {
			return nil, 0, err
		}
		if deadline != nil {
			row.SelectionDeadline = formatTime(*deadline)
		}
		paid, outstanding, invoiceCount, _, err := financeSlice(ctx, s.finance, row.CampaignID)
		if err != nil {
			return nil, 0, err
		}
		row.PaidPaise = paid
		row.PaymentStatus = paymentStatusLabel(paid, outstanding)
		row.InvoiceCount = invoiceCount
		row.InvoiceStatus = invoiceStatusLabel(paid > 0, invoiceCount)
		part, err := s.participationMetrics(ctx, row.CampaignID)
		if err != nil {
			return nil, 0, err
		}
		row.FundedCount = part.FundedCount
		row.SelectedCount = part.SelectedCount
		del, err := s.deliveryMetrics(ctx, row.CampaignID)
		if err != nil {
			return nil, 0, err
		}
		row.DeliveredCount = del.DeliveredCount
		row.OrderCount = del.OrderCount
		if query.PaymentStatus != "" && row.PaymentStatus != query.PaymentStatus {
			continue
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

func (s *Service) adminPending(summary AdminSummary) []PendingAction {
	pending := []PendingAction{}
	if summary.OpenEnquiryCount > 0 {
		pending = append(pending, PendingAction{Kind: "enquiry", Label: "Review new enquiries", Href: "/internal/admin/enquiries"})
	}
	if summary.PaidNoInvoiceCount > 0 {
		pending = append(pending, PendingAction{Kind: "invoice", Label: "Upload tax invoices for paid campaigns", Href: "/internal/admin/finance"})
	}
	if summary.PendingSelectionCount > 0 {
		pending = append(pending, PendingAction{Kind: "selection", Label: "Recipients still choosing gifts", Href: "/internal/admin/communications"})
	}
	if summary.OpenExceptionCount > 0 {
		pending = append(pending, PendingAction{Kind: "operations", Label: "Review operational exceptions", Href: "/internal/admin/orders"})
	}
	if summary.OpenIssueCount > 0 {
		pending = append(pending, PendingAction{Kind: "support", Label: "Review open help issues", Href: "/internal/admin/support"})
	}
	return pending
}

// SetAdminCompanyNotes stores internal company notes (admin only).
func (s *Service) SetAdminCompanyNotes(ctx context.Context, adminID, companyID, notes string) error {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE companies SET admin_notes=$2 WHERE id=$1::uuid`, companyID, strings.TrimSpace(notes))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return platform.ErrNotFound
	}
	return nil
}

func (s *Service) recentAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	page, err := s.listAudit(ctx, AuditQuery{Page: 1, PageSize: limit})
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}
