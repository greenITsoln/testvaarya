package support

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

// Service persists Help issues and private evidence.
type Service struct {
	pool  *pgxpool.Pool
	files files.Store
	now   func() time.Time
}

// New builds a support service.
func New(pool *pgxpool.Pool, store files.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, files: store, now: now}
}

func (s *Service) CreateHR(ctx context.Context, userID, companyID, requestID string, in CreateInput, attachments []AttachmentInput) (IssueSummary, error) {
	if err := validateCreate(SourceHR, in); err != nil {
		return IssueSummary{}, err
	}
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return IssueSummary{}, err
	}
	ctxPack, err := s.resolveContext(ctx, companyID, "", in.CampaignID, in.OrderID)
	if err != nil {
		return IssueSummary{}, err
	}
	return s.insert(ctx, insertParams{
		Source: SourceHR, CompanyID: companyID, UserID: userID, RequestID: requestID,
		Input: in, Attachments: attachments, Context: ctxPack,
	})
}

func (s *Service) CreateRecipient(ctx context.Context, userID, email, requestID string, in CreateInput, attachments []AttachmentInput) (IssueSummary, error) {
	if err := validateCreate(SourceRecipient, in); err != nil {
		return IssueSummary{}, err
	}
	ctxPack, err := s.resolveContext(ctx, "", email, in.CampaignID, in.OrderID)
	if err != nil {
		return IssueSummary{}, err
	}
	if ctxPack.CompanyID == "" {
		return IssueSummary{}, platform.ErrNotFound
	}
	return s.insert(ctx, insertParams{
		Source: SourceRecipient, CompanyID: ctxPack.CompanyID, RecipientID: ctxPack.RecipientID,
		UserID: userID, RequestID: requestID, Input: in, Attachments: attachments, Context: ctxPack,
		ContactEmail: email,
	})
}

func (s *Service) CreatePublic(ctx context.Context, ip, requestID string, in CreateInput, attachments []AttachmentInput) (IssueSummary, error) {
	if err := validateCreate(SourcePublic, in); err != nil {
		return IssueSummary{}, err
	}
	if err := s.guardPublic(ctx, ip, in); err != nil {
		if dup, ok := err.(*duplicateIssue); ok {
			return s.summaryByReference(ctx, dup.Reference)
		}
		return IssueSummary{}, err
	}
	ctxPack, err := s.resolveContext(ctx, "", strings.TrimSpace(in.Email), in.CampaignID, in.OrderID)
	if err != nil && !errors.Is(err, platform.ErrNotFound) {
		return IssueSummary{}, err
	}
	return s.insert(ctx, insertParams{
		Source: SourcePublic, RequestID: requestID, Input: in, Attachments: attachments, Context: ctxPack,
		ClientIP: ip, ContactName: strings.TrimSpace(in.Name), ContactEmail: strings.TrimSpace(in.Email),
		ContactPhone: strings.TrimSpace(in.Phone),
	})
}

type insertParams struct {
	Source        string
	CompanyID     string
	RecipientID   string
	UserID        string
	RequestID     string
	Input         CreateInput
	Attachments   []AttachmentInput
	Context       issueContext
	ClientIP      string
	ContactName   string
	ContactEmail  string
	ContactPhone  string
}

type issueContext struct {
	CompanyID   string
	RecipientID string
	CampaignID  string
	OrderID     string
	CampaignRef string
	OrderRef    string
	DeliveredAt *time.Time
	Extra       map[string]any
}

func (s *Service) insert(ctx context.Context, p insertParams) (IssueSummary, error) {
	var out IssueSummary
	err := s.tx(ctx, func(tx pgx.Tx) error {
		ref, err := s.nextReference(ctx, tx)
		if err != nil {
			return err
		}
		rawCtx, _ := json.Marshal(platform.Metadata(p.Context.Extra))
		var issueID string
		var created, updated time.Time
		err = tx.QueryRow(ctx, `
			INSERT INTO support_issues (
			  reference, category, message, source, company_id, campaign_id, order_id, recipient_id,
			  submitted_by, contact_name, contact_email, contact_phone, client_ip, fingerprint,
			  order_delivered_at, context
			) VALUES (
			  $1,$2,$3,$4,NULLIF($5,'')::uuid,NULLIF($6,'')::uuid,NULLIF($7,'')::uuid,NULLIF($8,'')::uuid,
			  NULLIF($9,'')::uuid,$10,$11,$12,NULLIF($13,'')::inet,NULLIF($14,''),
			  $15,$16::jsonb
			) RETURNING id::text, created_at, updated_at
		`, ref, strings.TrimSpace(p.Input.Category), strings.TrimSpace(p.Input.Message), p.Source,
			nullUUID(p.CompanyID), nullUUID(p.Context.CampaignID), nullUUID(p.Context.OrderID), nullUUID(p.Context.RecipientID),
			nullUUID(p.UserID), p.ContactName, p.ContactEmail, p.ContactPhone, p.ClientIP, publicFingerprint(p),
			p.Context.DeliveredAt, rawCtx).Scan(&issueID, &created, &updated)
		if err != nil {
			return err
		}
		if err := s.storeAttachments(ctx, tx, issueID, p.Attachments); err != nil {
			return err
		}
		summary := fmt.Sprintf("New %s issue %s", categoryLabel(p.Input.Category), ref)
		href := "/internal/admin/support/" + issueID
		if _, err := tx.Exec(ctx, `
			INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id, audience)
			VALUES ('issue.opened', 'support_issue', $1, $2, $3, NULLIF($4,'')::uuid, 'admin')
			ON CONFLICT (event_type, entity_id) DO NOTHING
		`, issueID, summary, href, nullUUID(p.CompanyID)); err != nil {
			return err
		}
		if err := audit(ctx, tx, p.UserID, p.CompanyID, "support_issue.created", issueID, p.RequestID, map[string]any{
			"source": p.Source, "category": p.Input.Category, "reference": ref,
		}); err != nil {
			return err
		}
		out = scanSummary(issueID, ref, p.Input.Category, StatusOpen, p.Source, p.Context.CampaignRef, p.Context.OrderRef, created, updated, nil)
		return nil
	})
	return out, err
}

func (s *Service) CompanyIssues(ctx context.Context, userID, companyID string) (CompanyIssues, error) {
	if err := s.requireCompany(ctx, userID, companyID); err != nil {
		return CompanyIssues{}, err
	}
	my, err := s.listWhere(ctx, `i.company_id=$1::uuid AND i.source='hr' AND i.submitted_by=$2::uuid`, companyID, userID)
	if err != nil {
		return CompanyIssues{}, err
	}
	employee, err := s.listWhere(ctx, `i.company_id=$1::uuid AND i.source='recipient'`, companyID)
	if err != nil {
		return CompanyIssues{}, err
	}
	open := 0
	for _, row := range employee {
		if row.Status == StatusOpen || row.Status == StatusInProgress {
			open++
		}
	}
	if my == nil {
		my = []IssueSummary{}
	}
	if employee == nil {
		employee = []IssueSummary{}
	}
	return CompanyIssues{MyIssues: my, EmployeeOpenCount: open, EmployeeIssues: employee}, nil
}

func (s *Service) RecipientIssues(ctx context.Context, email string) (RecipientIssues, error) {
	rows, err := s.listWhere(ctx, `
		i.recipient_id IN (
		  SELECT r.id FROM recipients r WHERE r.email_normalized = lower(btrim($1))
		)`, email)
	if err != nil {
		return RecipientIssues{}, err
	}
	if rows == nil {
		rows = []IssueSummary{}
	}
	return RecipientIssues{Issues: rows}, nil
}

func (s *Service) summaryByReference(ctx context.Context, reference string) (IssueSummary, error) {
	rows, err := s.listWhere(ctx, `i.reference=$1`, reference)
	if err != nil || len(rows) == 0 {
		return IssueSummary{}, platform.ErrNotFound
	}
	return rows[0], nil
}

func (s *Service) OpenCount(ctx context.Context, companyID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM support_issues
		WHERE company_id=$1::uuid AND status IN ('open','in_progress')
	`, companyID).Scan(&n)
	return n, err
}

func (s *Service) guardPublic(ctx context.Context, ip string, in CreateInput) error {
	if ip == "" {
		return platform.ErrRateLimited
	}
	var recent int
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM support_issues
		WHERE source='public' AND client_ip=$1::inet AND created_at > now() - interval '1 hour'
	`, ip).Scan(&recent)
	if recent >= 5 {
		return platform.ErrRateLimited
	}
	fp := publicFingerprintRaw(in)
	var existing string
	err := s.pool.QueryRow(ctx, `
		SELECT reference FROM support_issues
		WHERE fingerprint=$1 AND created_at > now() - interval '24 hours'
		ORDER BY created_at DESC LIMIT 1
	`, fp).Scan(&existing)
	if err == nil {
		return &duplicateIssue{Reference: existing}
	}
	return nil
}

type duplicateIssue struct {
	Reference string
}

func (d *duplicateIssue) Error() string { return "duplicate support issue" }

func publicFingerprint(p insertParams) string {
	if p.Source != SourcePublic {
		return ""
	}
	return publicFingerprintRaw(p.Input)
}

func publicFingerprintRaw(in CreateInput) string {
	raw := strings.ToLower(strings.TrimSpace(in.Email)) + "|" + strings.TrimSpace(in.Category)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Service) resolveContext(ctx context.Context, companyID, email, campaignID, orderID string) (issueContext, error) {
	out := issueContext{Extra: map[string]any{}}
	if orderID != "" {
		var camp, comp, recip, campRef, orderRef string
		var delivered *time.Time
		err := s.pool.QueryRow(ctx, `
			SELECT go.campaign_id::text, go.company_id::text, go.recipient_id::text, c.public_ref, go.reference, go.delivered_at
			FROM gift_orders go
			JOIN campaigns c ON c.id = go.campaign_id
			WHERE go.id=$1::uuid
		`, orderID).Scan(&camp, &comp, &recip, &campRef, &orderRef, &delivered)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, &platform.ValidationError{Fields: map[string]string{"orderId": "This order was not found."}}
		}
		if err != nil {
			return out, err
		}
		if companyID != "" && comp != companyID {
			return out, platform.ErrNotFound
		}
		if email != "" {
			var ok bool
			_ = s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM recipients WHERE id=$1::uuid AND email_normalized=lower(btrim($2)))`, recip, email).Scan(&ok)
			if !ok {
				return out, platform.ErrNotFound
			}
		}
		out.CampaignID, out.CompanyID, out.RecipientID = camp, comp, recip
		out.CampaignRef, out.OrderRef, out.DeliveredAt = campRef, orderRef, delivered
		out.OrderID = orderID
		return out, nil
	}
	if campaignID != "" {
		var comp, campRef string
		err := s.pool.QueryRow(ctx, `SELECT company_id::text, public_ref FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&comp, &campRef)
		if errors.Is(err, pgx.ErrNoRows) {
			return out, &platform.ValidationError{Fields: map[string]string{"campaignId": "This campaign was not found."}}
		}
		if err != nil {
			return out, err
		}
		if companyID != "" && comp != companyID {
			return out, platform.ErrNotFound
		}
		if email != "" {
			var ok bool
			_ = s.pool.QueryRow(ctx, `
				SELECT EXISTS(
				  SELECT 1 FROM campaign_participants cp
				  JOIN recipients r ON r.id = cp.recipient_id
				  WHERE cp.campaign_id=$1::uuid AND r.email_normalized=lower(btrim($2)) AND cp.lifecycle <> 'withdrawn'
				)
			`, campaignID, email).Scan(&ok)
			if !ok {
				return out, platform.ErrNotFound
			}
		}
		out.CampaignID, out.CompanyID, out.CampaignRef = campaignID, comp, campRef
	}
	return out, nil
}

func (s *Service) storeAttachments(ctx context.Context, tx pgx.Tx, issueID string, attachments []AttachmentInput) error {
	if s.files == nil && len(attachments) > 0 {
		return &platform.ValidationError{Fields: map[string]string{"photos": "File storage is unavailable."}}
	}
	for i, item := range attachments {
		key, err := randomKey()
		if err != nil {
			return err
		}
		if err := s.files.Put(ctx, key, item.Body); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO support_issue_attachments (issue_id, storage_key, content_type, byte_size, sha256, sort_order)
			VALUES ($1::uuid, $2, $3, $4, $5, $6)
		`, issueID, key, item.ContentType, len(item.Body), item.SHA256, i); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) listWhere(ctx context.Context, where string, args ...any) ([]IssueSummary, error) {
	query := fmt.Sprintf(`
		SELECT i.id::text, i.reference, i.category, i.status, i.source,
		  COALESCE(c.public_ref,''), COALESCE(go.reference,''), i.created_at, i.updated_at, i.resolved_at
		FROM support_issues i
		LEFT JOIN campaigns c ON c.id = i.campaign_id
		LEFT JOIN gift_orders go ON go.id = i.order_id
		WHERE %s
		ORDER BY i.created_at DESC
		LIMIT 200`, where)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []IssueSummary{}
	for rows.Next() {
		var item IssueSummary
		var cat, status, source, campRef, orderRef string
		var created, updated time.Time
		var resolved *time.Time
		if err := rows.Scan(&item.ID, &item.Reference, &cat, &status, &source, &campRef, &orderRef, &created, &updated, &resolved); err != nil {
			return nil, err
		}
		item = scanSummary(item.ID, item.Reference, cat, status, source, campRef, orderRef, created, updated, resolved)
		out = append(out, item)
	}
	return out, rows.Err()
}

func scanSummary(id, ref, cat, status, source, campRef, orderRef string, created, updated time.Time, resolved *time.Time) IssueSummary {
	item := IssueSummary{
		ID: id, Reference: ref, Category: cat, CategoryLabel: categoryLabel(cat),
		Status: status, Source: source, CampaignRef: campRef, OrderRef: orderRef,
		CreatedAt: created.UTC().Format(time.RFC3339), UpdatedAt: updated.UTC().Format(time.RFC3339),
	}
	if resolved != nil {
		item.ResolvedAt = resolved.UTC().Format(time.RFC3339)
	}
	return item
}

func (s *Service) nextReference(ctx context.Context, tx pgx.Tx) (string, error) {
	year := platform.Business(s.now()).Year()
	var n int
	err := tx.QueryRow(ctx, `
		INSERT INTO support_reference_counters (business_year, last_number) VALUES ($1, 1)
		ON CONFLICT (business_year) DO UPDATE SET last_number = support_reference_counters.last_number + 1
		RETURNING last_number
	`, year).Scan(&n)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("SUP-%d-%03d", year, n), nil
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

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func audit(ctx context.Context, tx pgx.Tx, actor, companyID, action, entity, requestID string, metadata map[string]any) error {
	raw, _ := json.Marshal(platform.Metadata(metadata))
	if requestID == "" {
		requestID = "support"
	}
	var actorID any
	if actor != "" {
		actorID = actor
	}
	var company any
	if companyID != "" {
		company = companyID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, 'support_issue', $4, $5, $6::jsonb)
	`, actorID, company, action, entity, requestID, raw)
	return err
}

func nullUUID(v string) string {
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return v
}

func randomKey() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func parseIP(raw string) string {
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	if net.ParseIP(strings.TrimSpace(raw)) == nil {
		return ""
	}
	return strings.TrimSpace(raw)
}

// ParseClientIP returns the loopback-safe client IP for abuse throttles.
func ParseClientIP(remoteAddr string, forwarded string) string {
	if strings.TrimSpace(forwarded) != "" {
		parts := strings.Split(forwarded, ",")
		if ip := parseIP(strings.TrimSpace(parts[0])); ip != "" {
			return ip
		}
	}
	return parseIP(remoteAddr)
}