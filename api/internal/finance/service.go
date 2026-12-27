package finance

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

var gstinPattern = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
var pinPattern = regexp.MustCompile(`^[0-9]{6}$`)

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Service prices campaigns and issues immutable quotations.
type Service struct {
	pool   *pgxpool.Pool
	drafts *campaign.Service
	authn  *auth.Service
	origin string
	appEnv string
	secret []byte
	now    func() time.Time
	gate   PaymentGate
	files  files.Store
}

// PaymentGate rechecks provider state before an unpaid campaign edit.
type PaymentGate interface {
	ReconcileBeforeEdit(ctx context.Context, companyID, quoteID string) error
}

// SetPaymentGate connects Phase 12 reconciliation. A nil gate keeps the database block only.
func (s *Service) SetPaymentGate(gate PaymentGate) {
	s.gate = gate
}

func New(pool *pgxpool.Pool, drafts *campaign.Service, authn *auth.Service, origin, appEnv string, secret []byte, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, drafts: drafts, authn: authn, origin: strings.TrimRight(origin, "/"), appEnv: appEnv, secret: secret, now: now}
}

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) role(ctx context.Context, q rowQuery, userID, companyID string, write bool) (string, error) {
	var role, status string
	err := q.QueryRow(ctx, `SELECT role, status FROM memberships WHERE company_id = $1::uuid AND user_id = $2::uuid`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return "", platform.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	switch role {
	case "owner", "hr_manager":
		return role, nil
	case "viewer", "finance_payer":
		if write {
			return "", platform.ErrForbidden
		}
		return role, nil
	default:
		return "", platform.ErrForbidden
	}
}

func (s *Service) Preview(ctx context.Context, userID, companyID, campaignID string) (Preview, error) {
	if _, err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return Preview{}, err
	}
	view, _, _, _, err := s.preview(ctx, s.pool, companyID, campaignID, nil)
	if err != nil {
		return Preview{}, err
	}
	if role, roleErr := s.role(ctx, s.pool, userID, companyID, false); roleErr == nil && role == "viewer" {
		view.Billing.GSTIN = ""
	}
	return view, nil
}

func (s *Service) preview(ctx context.Context, q rowQuery, companyID, campaignID string, tx pgx.Tx) (Preview, *Result, campaign.PricedDraft, Pricing, error) {
	var ready campaign.Readiness
	var priced campaign.PricedDraft
	var err error
	if tx != nil {
		ready, priced, err = s.drafts.DraftForQuoteTx(ctx, tx, companyID, campaignID)
	} else {
		ready, priced, err = s.drafts.DraftForQuote(ctx, companyID, campaignID)
	}
	if err != nil {
		return Preview{}, nil, campaign.PricedDraft{}, Pricing{}, err
	}
	billing, err := s.loadBilling(ctx, q, companyID, campaignID, false)
	if err != nil {
		return Preview{}, nil, campaign.PricedDraft{}, Pricing{}, err
	}
	pricing, err := s.loadPricing(ctx, q)
	if err != nil {
		return Preview{}, nil, campaign.PricedDraft{}, Pricing{}, err
	}
	view, result := s.assemble(ready, priced, billing, pricing)
	return view, result, priced, pricing, nil
}

func (s *Service) assemble(ready campaign.Readiness, priced campaign.PricedDraft, billing Billing, pricing Pricing) (Preview, *Result) {
	breakdown, result, cfgErr := s.evaluate(priced, pricing, billing)
	issues := append([]campaign.Issue{}, ready.Issues...)
	issues = append(issues, billingIssues(billing)...)
	if len(issues) > len(ready.Issues) {
		ready.Ready = false
		if ready.Message == "Ready for billing and review" {
			ready.Message = "Add billing details before submitting."
		}
	}
	if cfgErr != nil {
		ready.Ready = false
	}
	ready.Issues = issues
	products := make([]QuoteProduct, 0, len(priced.Products))
	for _, product := range priced.Products {
		products = append(products, QuoteProduct{
			ID: product.ID, Name: product.Name, BandLabel: product.BandLabel,
			PricePaise: product.PricePaise, InStock: product.InStock,
		})
	}
	return Preview{
		Campaign: priced.Campaign, CompanyName: priced.CompanyName,
		OfficeLabel: priced.OfficeLabel, OfficeCity: priced.OfficeCity, OfficePIN: priced.OfficePIN,
		DeadlineLabel: priced.Campaign.Projection.SelectionUntilLabel,
		ArrivalLabel:  priced.Campaign.Projection.ArrivalLabel,
		Unclaimed:     priced.Campaign.UnclaimedPreference, UnclaimedLabel: priced.Campaign.UnclaimedLabel,
		Billing: billing, Breakdown: breakdown, Readiness: ready, Copy: NoPlatformFee, Products: products,
	}, result
}

func (s *Service) evaluate(priced campaign.PricedDraft, pricing Pricing, billing Billing) (Breakdown, *Result, *Error) {
	amounts := make([]int64, 0, len(priced.Entitlements))
	for _, item := range priced.Entitlements {
		amounts = append(amounts, item.AmountPaise)
	}
	gift, sumErr := SumPaise(amounts)
	breakdown := Breakdown{
		Currency: "INR", GiftSubtotalPaise: gift, Bands: priced.Bands,
		Profile: pricing.Profile, Disclosure: pricing.disclosure(), Rounding: pricing.Rounding,
		TaxLabel: pricing.taxLabel(),
	}
	if priced.Bands == nil {
		breakdown.Bands = []campaign.BandTotal{}
	}
	if sumErr != nil {
		code := "invalid_amount"
		if errors.Is(sumErr, errOverflow) {
			code = "amount_overflow"
		}
		breakdown.ConfigurationCode = code
		breakdown.ConfigurationMessage = "The gift subtotal is not a valid amount."
		breakdown.Revision = fingerprint(priced, pricing, billing, nil, code)
		return breakdown, nil, fail(http.StatusUnprocessableEntity, code, breakdown.ConfigurationMessage)
	}
	delivery, cfgErr := pricing.commercial(s.appEnv, priced.Campaign.DeliveryMode)
	if cfgErr != nil {
		breakdown.CommercialReady = false
		breakdown.ConfigurationCode = cfgErr.Code
		breakdown.ConfigurationMessage = cfgErr.Message
		breakdown.Revision = fingerprint(priced, pricing, billing, nil, cfgErr.Code)
		return breakdown, nil, cfgErr
	}
	rate := 0
	if pricing.RateBps != nil {
		rate = *pricing.RateBps
	}
	result, err := Calculate(Terms{
		GiftSubtotalPaise: gift, DeliveryPaise: delivery, RateBps: rate, DeliveryTaxable: pricing.DeliveryTaxable,
	})
	if err != nil {
		code := "invalid_amount"
		message := "The quotation amount is not valid."
		if errors.Is(err, errOverflow) {
			code = "amount_overflow"
			message = "The quotation amount is too large."
		}
		if errors.Is(err, errRate) {
			code = "invalid_tax_rate"
			message = "The configured GST rate is not valid."
		}
		breakdown.ConfigurationCode = code
		breakdown.ConfigurationMessage = message
		breakdown.Revision = fingerprint(priced, pricing, billing, nil, code)
		return breakdown, nil, fail(http.StatusUnprocessableEntity, code, message)
	}
	breakdown.CommercialReady = true
	breakdown.DeliveryPaise = &result.DeliveryPaise
	breakdown.TaxablePaise = &result.TaxablePaise
	breakdown.RateBps = &result.RateBps
	breakdown.TaxPaise = &result.TaxPaise
	breakdown.TotalPaise = &result.TotalPaise
	breakdown.Revision = fingerprint(priced, pricing, billing, &result, "")
	return breakdown, &result, nil
}

func (s *Service) Billing(ctx context.Context, userID, companyID, campaignID string) (Billing, error) {
	role, err := s.role(ctx, s.pool, userID, companyID, false)
	if err != nil {
		return Billing{}, err
	}
	if _, err := s.drafts.Get(ctx, userID, companyID, campaignID); err != nil {
		return Billing{}, err
	}
	return s.loadBilling(ctx, s.pool, companyID, campaignID, role == "viewer")
}

func (s *Service) SaveBilling(ctx context.Context, userID, companyID, campaignID, requestID, rawCookie string, bill Billing) (Billing, error) {
	bill = cleanBilling(bill)
	if bill.GSTIN != "" && !gstinPattern.MatchString(bill.GSTIN) {
		return Billing{}, &platform.ValidationError{Fields: map[string]string{"gstin": "Enter a valid GSTIN."}}
	}
	if strings.TrimSpace(bill.LegalName) == "" {
		return Billing{}, &platform.ValidationError{Fields: map[string]string{"legalName": "Enter the billing name."}}
	}
	var saved Billing
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.role(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		var version int
		var status string
		err := tx.QueryRow(ctx, `SELECT version, status FROM campaigns WHERE id = $1::uuid AND company_id = $2::uuid FOR UPDATE`, campaignID, companyID).Scan(&version, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "draft" {
			return fail(http.StatusConflict, "conflict", "This campaign can no longer be edited.")
		}
		if version != bill.Version {
			return fail(http.StatusConflict, "conflict", "This draft changed in another session. Refresh and continue from the saved copy.")
		}
		current, err := s.loadBilling(ctx, tx, companyID, campaignID, false)
		if err != nil {
			return err
		}
		if bill.SaveAsDefault || sensitiveChange(current, bill) {
			if s.authn == nil {
				return platform.ErrForbidden
			}
			if err := s.authn.RequireFresh(ctx, rawCookie); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_billing (
			  campaign_id, company_id, legal_name, line1, city, state, pin, gstin, po_number, phone, email
			) VALUES (
			  $1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11
			)
			ON CONFLICT (campaign_id) DO UPDATE SET
			  legal_name = EXCLUDED.legal_name, line1 = EXCLUDED.line1, city = EXCLUDED.city,
			  state = EXCLUDED.state, pin = EXCLUDED.pin, gstin = EXCLUDED.gstin,
			  po_number = EXCLUDED.po_number, phone = EXCLUDED.phone, email = EXCLUDED.email,
			  updated_at = now()
		`, campaignID, companyID, bill.LegalName, bill.Line1, bill.City, bill.State, bill.PIN, bill.GSTIN, bill.PONumber, bill.Phone, bill.Email); err != nil {
			return err
		}
		if bill.SaveAsDefault {
			if _, err := tx.Exec(ctx, `
				UPDATE companies SET billing_legal_name=$2, billing_line1=$3, billing_city=$4, billing_state=$5,
				  billing_pin=$6, gstin=$7, billing_phone=$8, billing_email=$9
				WHERE id=$1::uuid
			`, companyID, bill.LegalName, bill.Line1, bill.City, bill.State, bill.PIN, bill.GSTIN, bill.Phone, bill.Email); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns SET version = version + 1, updated_by = $3::uuid
			WHERE id = $1::uuid AND company_id = $2::uuid AND status = 'draft'
		`, campaignID, companyID, userID); err != nil {
			return err
		}
		saved = bill
		saved.SaveAsDefault = false
		return s.audit(ctx, tx, userID, companyID, "campaign.billing", campaignID, requestID, map[string]any{
			"gstinChanged": current.GSTIN != bill.GSTIN, "saveAsDefault": bill.SaveAsDefault,
		})
	})
	return saved, err
}

func (s *Service) loadBilling(ctx context.Context, q rowQuery, companyID, campaignID string, hide bool) (Billing, error) {
	var bill Billing
	err := q.QueryRow(ctx, `
		SELECT legal_name, line1, city, state, pin, gstin, po_number, phone, email
		FROM campaign_billing WHERE campaign_id = $1::uuid AND company_id = $2::uuid
	`, campaignID, companyID).Scan(&bill.LegalName, &bill.Line1, &bill.City, &bill.State, &bill.PIN, &bill.GSTIN, &bill.PONumber, &bill.Phone, &bill.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		err = q.QueryRow(ctx, `
			SELECT billing_legal_name, billing_line1, billing_city, billing_state, billing_pin, gstin, billing_phone, billing_email
			FROM companies WHERE id = $1::uuid
		`, companyID).Scan(&bill.LegalName, &bill.Line1, &bill.City, &bill.State, &bill.PIN, &bill.GSTIN, &bill.Phone, &bill.Email)
	}
	if err != nil {
		return Billing{}, err
	}
	if hide {
		bill.GSTIN = ""
	}
	return bill, nil
}

func cleanBilling(bill Billing) Billing {
	bill.LegalName = strings.TrimSpace(bill.LegalName)
	bill.Line1 = strings.TrimSpace(bill.Line1)
	bill.City = strings.TrimSpace(bill.City)
	bill.State = strings.TrimSpace(bill.State)
	bill.PIN = strings.TrimSpace(bill.PIN)
	bill.GSTIN = strings.ToUpper(strings.TrimSpace(bill.GSTIN))
	bill.PONumber = strings.TrimSpace(bill.PONumber)
	bill.Phone = strings.TrimSpace(bill.Phone)
	bill.Email = strings.TrimSpace(bill.Email)
	return bill
}

func sensitiveChange(prev, next Billing) bool {
	return prev.LegalName != next.LegalName || prev.Line1 != next.Line1 || prev.City != next.City || prev.State != next.State || prev.PIN != next.PIN || prev.GSTIN != next.GSTIN
}

func billingIssues(bill Billing) []campaign.Issue {
	var issues []campaign.Issue
	if strings.TrimSpace(bill.LegalName) == "" {
		issues = append(issues, campaign.Issue{Step: "billing", Field: "legalName", Message: "Enter the legal billing name."})
	}
	if strings.TrimSpace(bill.Line1) == "" || strings.TrimSpace(bill.City) == "" || strings.TrimSpace(bill.State) == "" {
		issues = append(issues, campaign.Issue{Step: "billing", Field: "address", Message: "Enter the billing address, city and state."})
	}
	if !pinPattern.MatchString(strings.TrimSpace(bill.PIN)) {
		issues = append(issues, campaign.Issue{Step: "billing", Field: "pin", Message: "Enter a 6-digit PIN code."})
	}
	if bill.GSTIN != "" && !gstinPattern.MatchString(bill.GSTIN) {
		issues = append(issues, campaign.Issue{Step: "billing", Field: "gstin", Message: "Enter a valid GSTIN."})
	}
	return issues
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, actor, companyID, action, entity, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "finance"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, NULLIF($2, '')::uuid, $3, 'quotation', $4, $5, $6::jsonb)
	`, actor, companyID, action, entity, requestID, raw)
	return err
}
