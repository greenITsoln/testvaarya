package selection

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"varyaa/api/internal/platform"
)

// AdminExportQuery reuses list filters for operational exports.
type AdminExportQuery struct {
	CompanyID        string
	CampaignID       string
	Status           string
	DeliveryMode     string
	Search           string
	OfficeID         string
	SkipSelected     bool
	OrderIDs         []string
	LabelsOnlyPacked bool
}

const fulfilmentFrom = `
	FROM gift_orders go
	JOIN gift_selections gs ON gs.id = go.selection_id AND gs.status = 'active'
	JOIN funded_participations fp ON fp.id = go.funded_participation_id AND fp.state NOT IN ('superseded', 'settled')
	JOIN campaigns c ON c.id = go.campaign_id AND c.status NOT IN ('cancelled', 'draft', 'awaiting_payment')
	JOIN companies co ON co.id = go.company_id
	JOIN recipients r ON r.id = go.recipient_id AND r.company_id = go.company_id
	LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
	LEFT JOIN private_deliveries pd ON pd.selection_id = gs.id
	LEFT JOIN office_delivery_snapshots ods ON ods.selection_id = gs.id
	LEFT JOIN products p ON p.id = gs.product_id
	LEFT JOIN suppliers sup ON sup.id = p.supplier_id
`

// ProcurementLine groups active fulfilment quantities for Admin procurement.
type ProcurementLine struct {
	Vendor         string `json:"vendor"`
	Product        string `json:"product"`
	VendorSKU      string `json:"vendorSku"`
	Quantity       int    `json:"quantity"`
	UnitCostPaise  *int64 `json:"unitCostPaise,omitempty"`
	LineCostPaise  int64  `json:"lineCostPaise"`
}

// ProcurementSummary is an Admin-only procurement rollup.
type ProcurementSummary struct {
	Lines         []ProcurementLine `json:"lines"`
	TotalQuantity int               `json:"totalQuantity"`
	TotalCostPaise int64            `json:"totalCostPaise"`
}

type fulfilmentRow struct {
	orderID       string
	reference     string
	campaignRef   string
	companyName   string
	recipientName string
	employeeID    string
	phone         string
	department    string
	productName   string
	variantLabel  string
	deliveryMode  string
	addressLine   string
	pin           string
	status        string
	selectedAt    time.Time
	officeLabel   string
}

func exportWhere(query AdminExportQuery) (string, []any) {
	parts := []string{"WHERE true"}
	args := []any{}
	next := 1
	add := func(sql string, value any) {
		parts = append(parts, fmt.Sprintf(sql, next))
		args = append(args, value)
		next++
	}
	if query.CompanyID != "" {
		add(" AND go.company_id = $%d::uuid", query.CompanyID)
	}
	if query.CampaignID != "" {
		add(" AND go.campaign_id = $%d::uuid", query.CampaignID)
	}
	if query.Status != "" {
		add(" AND go.status = $%d", query.Status)
	}
	if query.DeliveryMode != "" {
		add(" AND gs.delivery_mode = $%d", query.DeliveryMode)
	}
	if query.OfficeID != "" {
		add(" AND ods.office_id = $%d::uuid", query.OfficeID)
	}
	if query.SkipSelected {
		parts = append(parts, " AND go.status <> 'selected'")
	}
	search := strings.TrimSpace(query.Search)
	if search != "" {
		pattern := "%" + strings.ToLower(search) + "%"
		parts = append(parts, fmt.Sprintf(` AND (
		  lower(go.reference) LIKE $%d OR lower(r.name) LIKE $%d OR lower(COALESCE(cc.email, r.email_normalized)) LIKE $%d
		)`, next, next+1, next+2))
		args = append(args, pattern, pattern, pattern)
		next += 3
	}
	if len(query.OrderIDs) > 0 {
		parts = append(parts, fmt.Sprintf(" AND go.id = ANY($%d::uuid[])", next))
		args = append(args, query.OrderIDs)
	}
	return strings.Join(parts, ""), args
}

func (s *Service) loadFulfilmentRows(ctx context.Context, query AdminExportQuery) ([]fulfilmentRow, error) {
	where, args := exportWhere(query)
	sql := `
		SELECT go.id::text, go.reference, c.public_ref, co.display_name, r.name,
		  COALESCE(r.employee_id, ''), COALESCE(cc.phone, r.phone), COALESCE(r.department, ''),
		  gs.product_name, gs.variant_label, gs.delivery_mode,
		  CASE
		    WHEN gs.delivery_mode = 'individual' THEN COALESCE(pd.line1, '')
		    WHEN gs.delivery_mode = 'office' THEN COALESCE(ods.line1, '')
		    ELSE ''
		  END,
		  CASE
		    WHEN gs.delivery_mode = 'individual' THEN COALESCE(pd.pin, '')
		    WHEN gs.delivery_mode = 'office' THEN COALESCE(ods.pin, '')
		    ELSE ''
		  END,
		  go.status, gs.confirmed_at, COALESCE(ods.label, '')
	` + fulfilmentFrom + where + `
		ORDER BY co.display_name, c.public_ref, go.reference`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []fulfilmentRow{}
	seen := map[string]struct{}{}
	for rows.Next() {
		var row fulfilmentRow
		if err := rows.Scan(&row.orderID, &row.reference, &row.campaignRef, &row.companyName, &row.recipientName,
			&row.employeeID, &row.phone, &row.department, &row.productName, &row.variantLabel, &row.deliveryMode,
			&row.addressLine, &row.pin, &row.status, &row.selectedAt, &row.officeLabel); err != nil {
			return nil, err
		}
		if _, ok := seen[row.orderID]; ok {
			continue
		}
		seen[row.orderID] = struct{}{}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AdminOrdersCSV returns the S18 admin order export.
func (s *Service) AdminOrdersCSV(ctx context.Context, query AdminExportQuery) ([]byte, error) {
	rows, err := s.loadFulfilmentRows(ctx, query)
	if err != nil {
		return nil, err
	}
	buf := &bytes.Buffer{}
	w := csv.NewWriter(buf)
	headers := []string{
		"Campaign ID", "Company", "Employee Name", "Employee ID", "Phone Number", "Department",
		"Gift", "Variant", "Delivery Mode", "Address", "PIN Code", "Order Status", "Selection Date",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}
	for _, row := range rows {
		mode := row.deliveryMode
		if mode == "office" {
			mode = "office"
		}
		record := []string{
			row.campaignRef,
			row.companyName,
			row.recipientName,
			row.employeeID,
			row.phone,
			row.department,
			row.productName,
			row.variantLabel,
			deliveryModeLabel(mode),
			row.addressLine,
			row.pin,
			StatusLabel(row.status),
			platform.Business(row.selectedAt).Format("2 Jan 2006"),
		}
		if err := w.Write(record); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

func deliveryModeLabel(mode string) string {
	switch mode {
	case "individual":
		return "Individual"
	case "office":
		return "Office"
	case "digital":
		return "Digital"
	default:
		return mode
	}
}

// AdminProcurementSummary rolls up vendor quantities for filtered orders.
func (s *Service) AdminProcurementSummary(ctx context.Context, query AdminExportQuery) (ProcurementSummary, error) {
	query.SkipSelected = true
	where, args := exportWhere(query)
	sql := `
		SELECT COALESCE(sup.name, 'Unassigned vendor'), gs.product_name, COALESCE(p.vendor_sku, ''),
		  COUNT(DISTINCT go.id)::int, p.procurement_cost_paise
	` + fulfilmentFrom + where + `
		GROUP BY sup.name, gs.product_id, gs.product_name, p.vendor_sku, p.procurement_cost_paise
		ORDER BY sup.name, gs.product_name`
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return ProcurementSummary{}, err
	}
	defer rows.Close()
	summary := ProcurementSummary{Lines: []ProcurementLine{}}
	for rows.Next() {
		var line ProcurementLine
		if err := rows.Scan(&line.Vendor, &line.Product, &line.VendorSKU, &line.Quantity, &line.UnitCostPaise); err != nil {
			return ProcurementSummary{}, err
		}
		if line.UnitCostPaise != nil {
			line.LineCostPaise = *line.UnitCostPaise * int64(line.Quantity)
		}
		summary.TotalQuantity += line.Quantity
		summary.TotalCostPaise += line.LineCostPaise
		summary.Lines = append(summary.Lines, line)
	}
	if err := rows.Err(); err != nil {
		return ProcurementSummary{}, err
	}
	if summary.Lines == nil {
		summary.Lines = []ProcurementLine{}
	}
	return summary, nil
}

// AdminOffices lists office destinations present in the filtered order set.
func (s *Service) AdminOffices(ctx context.Context, companyID, campaignID string) ([]AdminFilter, error) {
	args := []any{companyID, campaignID}
	sql := `
		SELECT DISTINCT ods.office_id::text, ods.label
	` + fulfilmentFrom + `
		WHERE gs.delivery_mode = 'office'
		  AND ($1 = '' OR go.company_id = $1::uuid)
		  AND ($2 = '' OR go.campaign_id = $2::uuid)
		ORDER BY ods.label`
	return scanFilters(ctx, s.pool, sql, args...)
}

// AdminLabelsPDF builds print-ready employee name slips.
func (s *Service) AdminLabelsPDF(ctx context.Context, query AdminExportQuery) ([]byte, string, error) {
	if query.SkipSelected || query.LabelsOnlyPacked {
		query.SkipSelected = true
	}
	rows, err := s.loadFulfilmentRows(ctx, query)
	if err != nil {
		return nil, "", err
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].companyName != rows[j].companyName {
			return rows[i].companyName < rows[j].companyName
		}
		return rows[i].recipientName < rows[j].recipientName
	})
	labels := make([]labelSheet, len(rows))
	for i, row := range rows {
		labels[i] = labelSheet{
			Name: row.recipientName, Reference: row.reference,
			Campaign: row.campaignRef, Company: row.companyName,
		}
	}
	body, pages, err := renderLabelPDF(labels)
	if err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("labels-%d-pages", pages)
	return body, name, nil
}

// AdminPackingPDF lists fulfilment lines for an office or campaign scope.
func (s *Service) AdminPackingPDF(ctx context.Context, query AdminExportQuery) ([]byte, string, error) {
	query.SkipSelected = true
	rows, err := s.loadFulfilmentRows(ctx, query)
	if err != nil {
		return nil, "", err
	}
	title := "Packing list"
	if query.OfficeID != "" && len(rows) > 0 && rows[0].officeLabel != "" {
		title = "Packing list · " + rows[0].officeLabel
	}
	lines := make([]packingLine, len(rows))
	for i, row := range rows {
		gift := row.productName
		if row.variantLabel != "" {
			gift += " · " + row.variantLabel
		}
		lines[i] = packingLine{
			Reference: row.reference,
			Name:      row.recipientName,
			Gift:      gift,
			Delivery:  deliveryModeLabel(row.deliveryMode),
			Status:    StatusLabel(row.status),
			Address:   strings.TrimSpace(row.addressLine + " " + row.pin),
		}
	}
	body, pages, err := renderPackingPDF(title, lines)
	if err != nil {
		return nil, "", err
	}
	return body, fmt.Sprintf("packing-%d-pages", pages), nil
}

// SupersededSelectionCounts ensures replacement history is not double-counted.
func (s *Service) SupersededSelectionCounts(ctx context.Context, campaignID string) (int, int, error) {
	var active, historical int
	err := s.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM gift_orders go JOIN gift_selections gs ON gs.id = go.selection_id
		     WHERE go.campaign_id=$1::uuid AND gs.status='active'),
		  (SELECT count(*) FROM gift_selections WHERE campaign_id=$1::uuid AND status='historical')
	`, campaignID).Scan(&active, &historical)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, nil
	}
	return active, historical, err
}
