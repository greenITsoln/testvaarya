package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/campaign"
)

// IncrementalMember is one additional recipient priced from a budget band.
type IncrementalMember struct {
	RecipientID string
	BandID      string
	BandLabel   string
	AmountPaise int64
}

// IncrementalProduct is a gift frozen on the incremental quotation only.
type IncrementalProduct struct {
	ID         string
	Name       string
	BandID     string
	BandLabel  string
	PricePaise int64
	InStock    bool
}

// IncrementalRequest is the server-priced addition. Client totals are not accepted.
type IncrementalRequest struct {
	Members   []IncrementalMember
	Products  []IncrementalProduct
	Deadline  time.Time
	ActorID   string
	RequestID string
}

// PriceIncremental applies the current commercial configuration to additional gift principal.
func (s *Service) PriceIncremental(ctx context.Context, q rowQuery, companyID, campaignID string, amounts []int64) (Result, Pricing, error) {
	var mode string
	err := q.QueryRow(ctx, `SELECT delivery_mode FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid`, campaignID, companyID).Scan(&mode)
	if err != nil {
		return Result{}, Pricing{}, err
	}
	pricing, err := s.loadPricing(ctx, q)
	if err != nil {
		return Result{}, Pricing{}, err
	}
	gift, err := SumPaise(amounts)
	if err != nil {
		return Result{}, Pricing{}, fail(http.StatusUnprocessableEntity, "invalid_amount", "The additional gift amount is not valid.")
	}
	delivery, cfgErr := pricing.commercial(s.appEnv, mode)
	if cfgErr != nil {
		return Result{}, pricing, cfgErr
	}
	rate := 0
	if pricing.RateBps != nil {
		rate = *pricing.RateBps
	}
	result, err := Calculate(Terms{GiftSubtotalPaise: gift, DeliveryPaise: delivery, RateBps: rate, DeliveryTaxable: pricing.DeliveryTaxable})
	if err != nil {
		return Result{}, pricing, fail(http.StatusUnprocessableEntity, "invalid_amount", "The additional quotation amount is not valid.")
	}
	return result, pricing, nil
}

// IssueIncremental writes a new quotation. It does not change a settled quotation.
func (s *Service) IssueIncremental(ctx context.Context, tx pgx.Tx, companyID, campaignID string, req IncrementalRequest) (string, Result, error) {
	amounts := make([]int64, 0, len(req.Members))
	for _, member := range req.Members {
		amounts = append(amounts, member.AmountPaise)
	}
	result, pricing, err := s.PriceIncremental(ctx, tx, companyID, campaignID, amounts)
	if err != nil {
		return "", Result{}, err
	}
	var parentID, billingRaw, companyName, campaignRef, campaignName, mode, po string
	err = tx.QueryRow(ctx, `
		SELECT id::text, billing::text, company_name, campaign_ref, campaign_name, delivery_mode, po_number
		FROM quotations
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND purpose='initial' AND lifecycle_status='settled'
		ORDER BY version DESC LIMIT 1
	`, campaignID, companyID).Scan(&parentID, &billingRaw, &companyName, &campaignRef, &campaignName, &mode, &po)
	if err != nil {
		return "", Result{}, fail(http.StatusConflict, "conflict", "The original settled quotation was not found.")
	}
	var open int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM quotations WHERE campaign_id=$1::uuid AND lifecycle_status='issued'`, campaignID).Scan(&open); err != nil {
		return "", Result{}, err
	}
	if open > 0 {
		return "", Result{}, fail(http.StatusConflict, "incremental_open", "An additional quotation is already waiting for payment.")
	}
	issued := s.now().UTC()
	expires := issued.Add(15 * 24 * time.Hour)
	if req.Deadline.Before(expires) {
		expires = req.Deadline
	}
	if !expires.After(issued) {
		return "", Result{}, fail(http.StatusConflict, "payment_after_deadline", "Additional funding is not available after the selection deadline.")
	}
	reference, err := nextQuoteRef(ctx, tx, campaign.BusinessYear(issued))
	if err != nil {
		return "", Result{}, err
	}
	var version int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM quotations WHERE campaign_id=$1::uuid`, campaignID).Scan(&version); err != nil {
		return "", Result{}, err
	}
	calcRaw, _ := json.Marshal(map[string]any{
		"purpose": "incremental", "parentQuotationId": parentID,
		"giftSubtotalPaise": result.GiftSubtotalPaise, "deliveryPaise": result.DeliveryPaise,
		"taxablePaise": result.TaxablePaise, "rateBps": result.RateBps, "taxPaise": result.TaxPaise,
		"totalPaise": result.TotalPaise, "policy": pricing.TaxPolicy, "deliveryTaxable": pricing.DeliveryTaxable,
		"rounding": pricing.Rounding, "profile": pricing.Profile, "version": pricing.Version,
	})
	supplierRaw, _ := json.Marshal(pricing.Supplier)
	bands := map[string]*campaign.BandTotal{}
	for _, member := range req.Members {
		band := bands[member.BandID]
		if band == nil {
			band = &campaign.BandTotal{BandID: member.BandID, Label: member.BandLabel}
			bands[member.BandID] = band
		}
		band.RecipientCount++
		band.TotalPaise += member.AmountPaise
	}
	priced := campaign.PricedDraft{Bands: make([]campaign.BandTotal, 0, len(bands))}
	for _, band := range bands {
		priced.Bands = append(priced.Bands, *band)
	}
	var quoteID string
	err = tx.QueryRow(ctx, `
		INSERT INTO quotations (
		  company_id, campaign_id, reference, version, currency, gift_subtotal_paise, delivery_paise,
		  taxable_paise, rate_bps, tax_paise, total_paise, recipient_count, delivery_mode, campaign_ref,
		  campaign_name, company_name, po_number, pricing_profile, pricing_version, tax_label, rounding,
		  billing, calculation, supplier, issued_at, expires_at, created_by, purpose, parent_quotation_id
		) VALUES (
		  $1::uuid, $2::uuid, $3, $4, 'INR', $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
		  $21::jsonb, $22::jsonb, $23::jsonb, $24, $25, $26::uuid, 'incremental', $27::uuid
		) RETURNING id::text
	`, companyID, campaignID, reference, version, result.GiftSubtotalPaise, result.DeliveryPaise,
		result.TaxablePaise, result.RateBps, result.TaxPaise, result.TotalPaise, len(req.Members),
		mode, campaignRef, campaignName, companyName, po, pricing.Profile, pricing.Version, pricing.taxLabel(), pricing.Rounding,
		billingRaw, calcRaw, supplierRaw, issued, expires, req.ActorID, parentID).Scan(&quoteID)
	if err != nil {
		return "", Result{}, err
	}
	if err := insertLines(ctx, tx, quoteID, priced, result, pricing.taxLabel()); err != nil {
		return "", Result{}, err
	}
	for _, member := range req.Members {
		if _, err := tx.Exec(ctx, `
			INSERT INTO quotation_entitlements (quotation_id, recipient_id, band_id, band_label, amount_paise)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5)
		`, quoteID, member.RecipientID, member.BandID, member.BandLabel, member.AmountPaise); err != nil {
			return "", Result{}, err
		}
	}
	for _, product := range req.Products {
		if _, err := tx.Exec(ctx, `
			INSERT INTO quotation_products (quotation_id, product_id, band_id, name, band_label, campaign_price_paise, in_stock)
			VALUES ($1::uuid, $2::uuid, NULLIF($3,'')::uuid, $4, $5, $6, $7)
			ON CONFLICT (quotation_id, product_id) DO NOTHING
		`, quoteID, product.ID, product.BandID, product.Name, product.BandLabel, product.PricePaise, product.InStock); err != nil {
			return "", Result{}, err
		}
	}
	token, sum, err := newToken()
	if err != nil {
		return "", Result{}, err
	}
	sealed, err := sealToken(s.secret, token)
	if err != nil {
		return "", Result{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO finance_capabilities (quotation_id, company_id, token_hash, token_sealed, expires_at)
		VALUES ($1::uuid, $2::uuid, $3, $4, $5)
	`, quoteID, companyID, sum, sealed, expires); err != nil {
		return "", Result{}, err
	}
	if err := s.audit(ctx, tx, req.ActorID, companyID, "quotation.incremental_created", quoteID, req.RequestID, map[string]any{
		"campaignId": campaignID, "parentQuotationId": parentID, "totalPaise": result.TotalPaise, "recipients": len(req.Members),
	}); err != nil {
		return "", Result{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ('quotation.incremental', 'quotation', $1, $2, '/app/workspace/campaigns', $3::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, quoteID, "Additional quotation "+reference+" is awaiting payment.", companyID); err != nil {
		return "", Result{}, err
	}
	return quoteID, result, nil
}
