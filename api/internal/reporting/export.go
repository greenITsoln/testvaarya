package reporting

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"time"

	"varyaa/api/internal/platform"
)

// ExportCampaignsCSV returns company-scoped campaign summary rows.
func (s *Service) ExportCampaignsCSV(ctx context.Context, userID, companyID string, query ListQuery) ([]byte, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return nil, err
	}
	filter, err := buildCampaignFilter(companyID, query, s.now())
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text, c.public_ref, c.name, c.status, o.name, c.updated_at
		`+filter.where+` ORDER BY c.updated_at DESC`, filter.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write([]string{"campaign_ref", "name", "status", "occasion", "updated_at", "paid_paise", "outstanding_paise", "payment_status", "funded", "selected", "delivered", "orders"})
	for rows.Next() {
		var id, ref, name, status, occasion string
		var updated time.Time
		if err := rows.Scan(&id, &ref, &name, &status, &occasion, &updated); err != nil {
			return nil, err
		}
		paid, outstanding, _, _, _ := financeSlice(ctx, s.finance, id)
		part, _ := s.participationMetrics(ctx, id)
		del, _ := s.deliveryMetrics(ctx, id)
		_ = w.Write([]string{
			platform.SafeCSVCell(ref), platform.SafeCSVCell(name), platform.SafeCSVCell(status), platform.SafeCSVCell(occasion),
			platform.SafeCSVCell(updated.UTC().Format(time.RFC3339)),
			fmt.Sprintf("%d", paid), fmt.Sprintf("%d", outstanding), platform.SafeCSVCell(paymentStatusLabel(paid, outstanding)),
			fmt.Sprintf("%d", part.FundedCount), fmt.Sprintf("%d", part.SelectedCount), fmt.Sprintf("%d", del.DeliveredCount), fmt.Sprintf("%d", del.OrderCount),
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportSelectionsCSV returns HR-safe selection rows without private addresses.
func (s *Service) ExportSelectionsCSV(ctx context.Context, userID, companyID string, query ListQuery) ([]byte, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.public_ref, r.name, COALESCE(r.employee_id,''), COALESCE(r.department,''),
		  p.name, gs.variant_label, gs.delivery_mode, go.status, gs.selected_at
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id AND gs.status = 'active'
		JOIN funded_participations fp ON fp.id = go.funded_participation_id AND fp.state NOT IN ('superseded', 'settled')
		JOIN campaigns c ON c.id = go.campaign_id AND c.company_id = $1::uuid
		JOIN recipients r ON r.id = go.recipient_id
		JOIN products p ON p.id = gs.product_id
		WHERE c.status NOT IN ('draft','cancelled')
		ORDER BY c.public_ref, r.name
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write([]string{"campaign_ref", "employee_name", "employee_id", "department", "gift", "variant", "delivery_mode", "order_status", "selection_date"})
	for rows.Next() {
		var ref, name, emp, dept, gift, variant, mode, status string
		var selected time.Time
		if err := rows.Scan(&ref, &name, &emp, &dept, &gift, &variant, &mode, &status, &selected); err != nil {
			return nil, err
		}
		_ = w.Write([]string{
			platform.SafeCSVCell(ref), platform.SafeCSVCell(name), platform.SafeCSVCell(emp), platform.SafeCSVCell(dept),
			platform.SafeCSVCell(gift), platform.SafeCSVCell(variant), platform.SafeCSVCell(mode), platform.SafeCSVCell(status),
			platform.SafeCSVCell(selected.UTC().Format(time.RFC3339)),
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportOrdersCSV returns HR fulfilment progress without delivery addresses.
func (s *Service) ExportOrdersCSV(ctx context.Context, userID, companyID string, query ListQuery) ([]byte, error) {
	return s.ExportSelectionsCSV(ctx, userID, companyID, query)
}

// ExportPaymentsCSV returns captured payment history for one company.
func (s *Service) ExportPaymentsCSV(ctx context.Context, userID, companyID string, query ListQuery) ([]byte, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.public_ref, q.reference, q.version, l.purpose, l.amount_paise, l.created_at
		FROM ledger_entries l
		JOIN campaigns c ON c.id = l.campaign_id AND c.company_id = $1::uuid
		JOIN quotations q ON q.id = l.quotation_id
		ORDER BY l.created_at
	`, companyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write([]string{"campaign_ref", "quotation_reference", "quotation_version", "purpose", "amount_paise", "captured_at"})
	for rows.Next() {
		var ref, qref, purpose string
		var version int
		var amount int64
		var at time.Time
		if err := rows.Scan(&ref, &qref, &version, &purpose, &amount, &at); err != nil {
			return nil, err
		}
		_ = w.Write([]string{
			platform.SafeCSVCell(ref), platform.SafeCSVCell(qref), fmt.Sprintf("%d", version), platform.SafeCSVCell(purpose),
			fmt.Sprintf("%d", amount), platform.SafeCSVCell(at.UTC().Format(time.RFC3339)),
		})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// ExportUnusedCSV returns unused principal figures per campaign.
func (s *Service) ExportUnusedCSV(ctx context.Context, userID, companyID string, query ListQuery) ([]byte, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return nil, err
	}
	filter, err := buildCampaignFilter(companyID, query, s.now())
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id::text, c.public_ref, c.name `+filter.where+` ORDER BY c.public_ref`, filter.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	_ = w.Write([]string{"campaign_ref", "name", "unused_principal_paise"})
	for rows.Next() {
		var id, ref, name string
		if err := rows.Scan(&id, &ref, &name); err != nil {
			return nil, err
		}
		unused, _ := s.unusedPrincipal(ctx, companyID, id)
		_ = w.Write([]string{platform.SafeCSVCell(ref), platform.SafeCSVCell(name), fmt.Sprintf("%d", unused)})
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}