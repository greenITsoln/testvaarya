package finance

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

const maxInvoiceBytes = 10_485_760

// SetFileStore attaches protected blob storage for tax invoice PDFs.
func (s *Service) SetFileStore(store files.Store) {
	s.files = store
}

func normalizeInvoiceNumber(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	var b strings.Builder
	for _, r := range trimmed {
		if r == ' ' || r == '-' || r == '_' || r == '/' {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return trimmed, b.String()
}

func parseInvoiceDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fail(http.StatusUnprocessableEntity, "invalid_input", "Enter the invoice date.")
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fail(http.StatusUnprocessableEntity, "invalid_input", "Use an invoice date in YYYY-MM-DD format.")
	}
	return t, nil
}

func (s *Service) selectionAllowsInvoice(ctx context.Context, q rowQuery, campaignID string) (string, string, error) {
	var companyID, status string
	var deadline *time.Time
	err := q.QueryRow(ctx, `
		SELECT company_id::text, status, selection_deadline
		FROM campaigns WHERE id=$1::uuid
	`, campaignID).Scan(&companyID, &status, &deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", platformErrNotFound()
	}
	if err != nil {
		return "", "", err
	}
	now := s.now().UTC()
	if status == "live" && (deadline == nil || now.Before(deadline.UTC())) {
		return "", "", fail(http.StatusUnprocessableEntity, "selection_not_closed", "Tax invoices can be uploaded only after the selection deadline has passed.")
	}
	if status == "draft" || status == "awaiting_payment" || status == "cancelled" || status == "archived" {
		return "", "", fail(http.StatusUnprocessableEntity, "campaign_not_invoiceable", "This campaign is not ready for tax invoice upload.")
	}
	return companyID, status, nil
}

func platformErrNotFound() error {
	return fail(http.StatusNotFound, "not_found", "Resource unavailable")
}

// UploadTaxInvoice stores an external PDF for one campaign.
func (s *Service) UploadTaxInvoice(ctx context.Context, adminID, campaignID, requestID string, in UploadInvoiceInput, declaredType string, body []byte) (TaxInvoice, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return TaxInvoice{}, err
	}
	if s.files == nil {
		return TaxInvoice{}, fail(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured.")
	}
	display, normalized := normalizeInvoiceNumber(in.InvoiceNumber)
	if display == "" || normalized == "" {
		return TaxInvoice{}, &Error{Status: http.StatusUnprocessableEntity, Code: "invalid_input", Message: "Enter the tax invoice number.", Fields: map[string]string{"invoiceNumber": "Required"}}
	}
	invoiceDate, err := parseInvoiceDate(in.InvoiceDate)
	if err != nil {
		return TaxInvoice{}, err
	}
	if len(body) == 0 || len(body) > maxInvoiceBytes {
		return TaxInvoice{}, fail(http.StatusUnprocessableEntity, "file_size", "The PDF must be between 1 byte and 10 MB.")
	}
	if !files.SniffPDF(body) {
		return TaxInvoice{}, fail(http.StatusUnprocessableEntity, "file_type", "Upload a valid PDF tax invoice.")
	}
	if declared := strings.TrimSpace(strings.Split(declaredType, ";")[0]); declared != "" && !strings.EqualFold(declared, "application/pdf") {
		return TaxInvoice{}, fail(http.StatusUnprocessableEntity, "file_type", "Upload a valid PDF tax invoice.")
	}
	var created TaxInvoice
	err = s.tx(ctx, func(tx pgx.Tx) error {
		companyID, _, err := s.selectionAllowsInvoice(ctx, tx, campaignID)
		if err != nil {
			return err
		}
		var dup int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM tax_invoices WHERE invoice_number_normalized=$1`, normalized).Scan(&dup); err != nil {
			return err
		}
		if dup > 0 {
			return fail(http.StatusConflict, "duplicate_invoice_number", "This invoice number is already recorded.")
		}
		key, err := randomStorageKey()
		if err != nil {
			return err
		}
		if err := s.files.Put(ctx, key, body); err != nil {
			return err
		}
		var fileID string
		hash := sha256.Sum256(body)
		if err := tx.QueryRow(ctx, `
			INSERT INTO file_metadata (company_id, storage_key, content_type, byte_size, sha256, created_by)
			VALUES ($1::uuid, $2, 'application/pdf', $3, $4, $5::uuid) RETURNING id::text
		`, companyID, key, len(body), hex.EncodeToString(hash[:]), adminID).Scan(&fileID); err != nil {
			_ = s.files.Delete(ctx, key)
			return err
		}
		var invoiceID string
		var uploadedAt time.Time
		if err := tx.QueryRow(ctx, `
			INSERT INTO tax_invoices (
			  company_id, campaign_id, invoice_number, invoice_number_normalized, invoice_date, file_id, uploaded_by, notes
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5::date, $6::uuid, $7::uuid, $8)
			RETURNING id::text, uploaded_at
		`, companyID, campaignID, display, normalized, invoiceDate.Format("2006-01-02"), fileID, adminID, strings.TrimSpace(in.Notes)).Scan(&invoiceID, &uploadedAt); err != nil {
			_ = s.files.Delete(ctx, key)
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "tax_invoices_normalized") {
				return fail(http.StatusConflict, "duplicate_invoice_number", "This invoice number is already recorded.")
			}
			return err
		}
		created.ID = invoiceID
		created.UploadedAt = uploadedAt.UTC().Format(time.RFC3339)
		created.InvoiceNumber = display
		created.InvoiceDate = invoiceDate.Format("2006-01-02")
		created.CompanyID = companyID
		created.CampaignID = campaignID
		created.FileID = fileID
		if err := s.audit(ctx, tx, adminID, companyID, "invoice.uploaded", invoiceID, requestID, map[string]any{
			"invoiceNumber": display, "campaignId": campaignID, "fileId": fileID, "entityType": "tax_invoice",
		}); err != nil {
			return err
		}
		summary := "Tax invoice " + display + " was uploaded for download in Finance & Reports."
		if _, err := tx.Exec(ctx, `
			INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id, audience)
			VALUES ('invoice.ready', 'tax_invoice', $1, $2, '/app/workspace/finance', $3::uuid, 'company')
			ON CONFLICT (event_type, entity_id) DO UPDATE SET summary = EXCLUDED.summary, created_at = now(), read_at = NULL
		`, invoiceID, summary, companyID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
			VALUES ('invoice.uploaded', 'tax_invoice', $1, $2, '/internal/admin/finance', $3::uuid)
			ON CONFLICT (event_type, entity_id) DO NOTHING
		`, invoiceID, "Tax invoice "+display+" uploaded", companyID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return TaxInvoice{}, err
	}
	row, err := s.loadCampaignFinanceSummary(ctx, s.pool, created.CampaignID, true)
	if err != nil {
		return created, nil
	}
	for _, item := range row.Invoices {
		if item.ID == created.ID {
			return item, nil
		}
	}
	return created, nil
}

func (s *Service) AdminFinanceDashboard(ctx context.Context, adminID string, q AdminFinanceQuery) (AdminFinancePage, error) {
	if err := s.requireAdmin(ctx, adminID); err != nil {
		return AdminFinancePage{}, err
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize <= 0 || q.PageSize > 100 {
		q.PageSize = 25
	}
	where := []string{"c.status NOT IN ('draft')"}
	args := []any{}
	add := func(cond string, val any) {
		args = append(args, val)
		where = append(where, strings.Replace(cond, "$?", "$"+strconv.Itoa(len(args)), 1))
	}
	if q.CompanyID != "" {
		add("c.company_id = $?::uuid", q.CompanyID)
	}
	if q.CampaignID != "" {
		add("c.id = $?::uuid", q.CampaignID)
	}
	if q.PaidNoInvoice {
		where = append(where, `EXISTS (SELECT 1 FROM ledger_entries l WHERE l.campaign_id = c.id)`)
		where = append(where, `NOT EXISTS (SELECT 1 FROM tax_invoices t WHERE t.campaign_id = c.id)`)
	}
	baseWhere := strings.Join(where, " AND ")
	countSQL := `SELECT count(*) FROM campaigns c WHERE ` + baseWhere
	var total int
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return AdminFinancePage{}, err
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, q.PageSize, (q.Page-1)*q.PageSize)
	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text
		FROM campaigns c
		WHERE `+baseWhere+`
		ORDER BY c.updated_at DESC
		LIMIT $`+strconv.Itoa(len(args)+1)+` OFFSET $`+strconv.Itoa(len(args)+2), listArgs...)
	if err != nil {
		return AdminFinancePage{}, err
	}
	defer rows.Close()
	items := []CampaignFinanceSummary{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return AdminFinancePage{}, err
		}
		summary, err := s.loadCampaignFinanceSummary(ctx, s.pool, id, true)
		if err != nil {
			return AdminFinancePage{}, err
		}
		if !matchFinanceFilters(summary, q) {
			continue
		}
		items = append(items, summary)
	}
	if err := rows.Err(); err != nil {
		return AdminFinancePage{}, err
	}
	companies, campaigns, err := s.financeFilters(ctx)
	if err != nil {
		return AdminFinancePage{}, err
	}
	return AdminFinancePage{Items: items, Page: q.Page, PageSize: q.PageSize, Total: total, Companies: companies, Campaigns: campaigns}, nil
}

func matchFinanceFilters(row CampaignFinanceSummary, q AdminFinanceQuery) bool {
	if q.PaymentStatus != "" && row.PaymentStatus != q.PaymentStatus {
		return false
	}
	if q.InvoiceStatus != "" && row.InvoiceStatus != q.InvoiceStatus {
		return false
	}
	if q.PaidNoInvoice && !(row.HasPaidCapture && row.InvoiceCount == 0) {
		return false
	}
	return true
}

func (s *Service) CompanyFinanceReport(ctx context.Context, userID, companyID string, includeUnused func(context.Context, string, string) (*CampaignUnused, error)) (CompanyFinanceReport, error) {
	if err := s.companyFinanceRole(ctx, userID, companyID); err != nil {
		return CompanyFinanceReport{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text FROM campaigns
		WHERE company_id=$1::uuid AND status NOT IN ('draft')
		ORDER BY updated_at DESC LIMIT 100
	`, companyID)
	if err != nil {
		return CompanyFinanceReport{}, err
	}
	defer rows.Close()
	var campaigns []CampaignFinanceSummary
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return CompanyFinanceReport{}, err
		}
		summary, err := s.loadCampaignFinanceSummary(ctx, s.pool, id, false)
		if err != nil {
			return CompanyFinanceReport{}, err
		}
		if includeUnused != nil {
			unused, err := includeUnused(ctx, companyID, id)
			if err == nil && unused != nil {
				summary.Unused = unused
			}
		}
		campaigns = append(campaigns, summary)
	}
	return CompanyFinanceReport{
		CompanyID: companyID,
		Campaigns: campaigns,
		Copy:      "Quotations and order summaries are not tax invoices. Download approved tax invoices here after Varyaa uploads them.",
	}, rows.Err()
}

func (s *Service) companyFinanceRole(ctx context.Context, userID, companyID string) error {
	role, err := s.role(ctx, s.pool, userID, companyID, false)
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

func (s *Service) OpenTaxInvoice(ctx context.Context, userID, companyID, invoiceID string, admin bool) ([]byte, string, error) {
	var storedCompany, number, fileID string
	err := s.pool.QueryRow(ctx, `
		SELECT company_id::text, invoice_number, file_id::text FROM tax_invoices WHERE id=$1::uuid
	`, invoiceID).Scan(&storedCompany, &number, &fileID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", platformErrNotFound()
	}
	if err != nil {
		return nil, "", err
	}
	if admin {
		if err := s.requireAdmin(ctx, userID); err != nil {
			return nil, "", err
		}
	} else {
		if err := s.companyFinanceRole(ctx, userID, companyID); err != nil {
			return nil, "", err
		}
		if storedCompany != companyID {
			return nil, "", platformErrNotFound()
		}
	}
	var key string
	if err := s.pool.QueryRow(ctx, `SELECT storage_key FROM file_metadata WHERE id=$1::uuid AND company_id=$2::uuid`, fileID, storedCompany).Scan(&key); err != nil {
		return nil, "", platformErrNotFound()
	}
	if s.files == nil {
		return nil, "", fail(http.StatusServiceUnavailable, "storage_unavailable", "File storage is not configured.")
	}
	body, err := s.files.Open(ctx, key)
	return body, number + ".pdf", err
}

// CampaignSummary returns finance fields for dashboards and exports (not a tax invoice).
func (s *Service) CampaignSummary(ctx context.Context, campaignID string) (CampaignFinanceSummary, error) {
	return s.loadCampaignFinanceSummary(ctx, s.pool, campaignID, false)
}

func (s *Service) loadCampaignFinanceSummary(ctx context.Context, q rowQuery, campaignID string, admin bool) (CampaignFinanceSummary, error) {
	var row CampaignFinanceSummary
	var deadline *time.Time
	err := q.QueryRow(ctx, `
		SELECT c.id::text, c.public_ref, c.name, c.status, c.company_id::text, co.display_name, c.selection_deadline
		FROM campaigns c JOIN companies co ON co.id = c.company_id
		WHERE c.id=$1::uuid
	`, campaignID).Scan(&row.CampaignID, &row.CampaignRef, &row.CampaignName, &row.CampaignStatus, &row.CompanyID, &row.CompanyName, &deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, platformErrNotFound()
	}
	if err != nil {
		return row, err
	}
	if deadline != nil {
		row.SelectionDeadline = deadline.UTC().Format(time.RFC3339)
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(SUM(amount_paise),0) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID).Scan(&row.PaidPaise); err != nil {
		return row, err
	}
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(q.total_paise),0)
		FROM quotations q
		WHERE q.campaign_id=$1::uuid AND q.lifecycle_status='issued'
		  AND NOT EXISTS (SELECT 1 FROM payment_captures c WHERE c.quotation_id=q.id AND c.effective)
	`, campaignID).Scan(&row.OutstandingPaise); err != nil {
		return row, err
	}
	row.HasPaidCapture = row.PaidPaise > 0
	row.PaymentStatus = campaignPaymentStatus(row.PaidPaise, row.OutstandingPaise)
	quotes, err := s.loadQuotationFinanceRows(ctx, q, campaignID)
	if err != nil {
		return row, err
	}
	row.Quotations = quotes
	payments, err := s.loadPaymentHistory(ctx, q, campaignID)
	if err != nil {
		return row, err
	}
	row.Payments = payments
	invoices, err := s.loadTaxInvoices(ctx, q, campaignID)
	if err != nil {
		return row, err
	}
	row.Invoices = invoices
	row.InvoiceCount = len(invoices)
	row.InvoiceStatus = invoiceStatus(row.HasPaidCapture, row.InvoiceCount)
	if row.InvoiceCount > 0 {
		row.InvoiceReady = true
		row.InvoiceReadyNotice = "Tax invoice ready — download from the list below. This is not your quotation or order summary."
	}
	_ = admin
	return row, nil
}

func campaignPaymentStatus(paid, outstanding int64) string {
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

func invoiceStatus(hasPaid bool, count int) string {
	if count > 0 {
		return "uploaded"
	}
	if hasPaid {
		return "awaiting_upload"
	}
	return "none"
}

func (s *Service) loadQuotationFinanceRows(ctx context.Context, q rowQuery, campaignID string) ([]QuotationFinanceRow, error) {
	rows, err := q.Query(ctx, `
		SELECT q.id::text, q.reference, q.version, q.total_paise, q.lifecycle_status, q.issued_at,
		  CASE WHEN q.version = 1 THEN 'initial' ELSE 'incremental' END
		FROM quotations q WHERE q.campaign_id=$1::uuid ORDER BY q.version
	`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QuotationFinanceRow{}
	for rows.Next() {
		var item QuotationFinanceRow
		var issued time.Time
		if err := rows.Scan(&item.ID, &item.Reference, &item.Version, &item.TotalPaise, &item.EffectiveStatus, &issued, &item.Purpose); err != nil {
			return nil, err
		}
		item.IssuedAt = issued.UTC().Format(time.RFC3339)
		item.PaymentStatus = "awaiting_payment"
		_ = q.QueryRow(ctx, `
			SELECT CASE
			  WHEN EXISTS (SELECT 1 FROM payment_captures c WHERE c.quotation_id=$1::uuid AND c.effective) THEN 'paid'
			  WHEN EXISTS (SELECT 1 FROM payment_operations o WHERE o.quotation_id=$1::uuid AND o.status IN ('pending','uncertain','reserving','review')) THEN 'pending'
			  ELSE 'awaiting_payment' END
		`, item.ID).Scan(&item.PaymentStatus)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) loadPaymentHistory(ctx context.Context, q rowQuery, campaignID string) ([]PaymentHistoryEntry, error) {
	rows, err := q.Query(ctx, `
		SELECT l.created_at, l.purpose, l.quotation_id::text, q.reference, q.version, l.amount_paise
		FROM ledger_entries l
		JOIN quotations q ON q.id = l.quotation_id
		WHERE l.campaign_id=$1::uuid
		ORDER BY l.created_at
	`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PaymentHistoryEntry{}
	for rows.Next() {
		var item PaymentHistoryEntry
		var at time.Time
		if err := rows.Scan(&at, &item.Purpose, &item.QuotationID, &item.QuotationRef, &item.QuotationVer, &item.AmountPaise); err != nil {
			return nil, err
		}
		item.CapturedAt = at.UTC().Format(time.RFC3339)
		item.PaymentStatus = "paid"
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) loadTaxInvoices(ctx context.Context, q rowQuery, campaignID string) ([]TaxInvoice, error) {
	rows, err := q.Query(ctx, `
		SELECT t.id::text, t.invoice_number, t.invoice_date::text, t.company_id::text, t.campaign_id::text,
		  c.public_ref, c.name, t.file_id::text, t.uploaded_at, t.notes
		FROM tax_invoices t
		JOIN campaigns c ON c.id = t.campaign_id
		WHERE t.campaign_id=$1::uuid
		ORDER BY t.invoice_date DESC, t.uploaded_at DESC
	`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TaxInvoice{}
	for rows.Next() {
		var item TaxInvoice
		var uploaded time.Time
		if err := rows.Scan(&item.ID, &item.InvoiceNumber, &item.InvoiceDate, &item.CompanyID, &item.CampaignID,
			&item.CampaignRef, &item.CampaignName, &item.FileID, &uploaded, &item.Notes); err != nil {
			return nil, err
		}
		item.UploadedAt = uploaded.UTC().Format(time.RFC3339)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) financeFilters(ctx context.Context) ([]AdminFinanceFilter, []AdminFinanceFilter, error) {
	companies := []AdminFinanceFilter{}
	campaigns := []AdminFinanceFilter{}
	rows, err := s.pool.Query(ctx, `SELECT id::text, display_name FROM companies ORDER BY display_name LIMIT 200`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var item AdminFinanceFilter
		if err := rows.Scan(&item.ID, &item.Label); err != nil {
			rows.Close()
			return nil, nil, err
		}
		companies = append(companies, item)
	}
	rows.Close()
	rows, err = s.pool.Query(ctx, `SELECT id::text, public_ref || ' — ' || name FROM campaigns WHERE status NOT IN ('draft') ORDER BY updated_at DESC LIMIT 200`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AdminFinanceFilter
		if err := rows.Scan(&item.ID, &item.Label); err != nil {
			return nil, nil, err
		}
		campaigns = append(campaigns, item)
	}
	return companies, campaigns, rows.Err()
}

func randomStorageKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}
