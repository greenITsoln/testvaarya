package finance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/platform"
)

func (s *Service) Submit(ctx context.Context, userID, companyID, campaignID, requestID, idemKey string, in SubmitInput) (Quote, error) {
	if !in.Confirm {
		return Quote{}, &platform.ValidationError{Fields: map[string]string{"confirm": "Confirm the quotation before submitting."}}
	}
	if len(idemKey) < 8 || len(idemKey) > 80 {
		return Quote{}, fail(http.StatusBadRequest, "invalid_request", "Idempotency-Key is required.")
	}
	var quoteID string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.role(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		var version int
		var status string
		err := tx.QueryRow(ctx, `SELECT version, status FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, campaignID, companyID).Scan(&version, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		view, result, priced, pricing, err := s.preview(ctx, tx, companyID, campaignID, tx)
		if err != nil {
			return err
		}
		hash := requestHash(campaignID, in.Version, in.CalculationRevision, view.Billing)
		if status != "draft" {
			id, err := s.matchReplay(ctx, tx, companyID, idemKey, hash)
			if err != nil {
				return err
			}
			quoteID = id
			return nil
		}
		var existing int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance_idempotency WHERE company_id=$1::uuid AND idempotency_key=$2`, companyID, idemKey).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return fail(http.StatusConflict, "idempotency_conflict", "This submission key was already used for a different quotation.")
		}
		if version != in.Version {
			return fail(http.StatusConflict, "conflict", "This draft changed in another session. Refresh and continue from the saved copy.")
		}
		for _, issue := range view.Readiness.Issues {
			if issue.Step != "billing" {
				return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: view.Readiness.Message, Issues: view.Readiness.Issues}
			}
		}
		if issues := billingIssues(view.Billing); len(issues) > 0 {
			return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Message: "Add billing details before submitting.", Issues: issues}
		}
		if result == nil {
			code := view.Breakdown.ConfigurationCode
			if code == "" {
				code = "pricing_configuration_required"
			}
			return fail(http.StatusUnprocessableEntity, code, view.Breakdown.ConfigurationMessage)
		}
		if in.CalculationRevision == "" || in.CalculationRevision != view.Breakdown.Revision {
			return fail(http.StatusConflict, "calculation_conflict", "The quotation changed. Review the updated total before submitting.")
		}
		issued := s.now().UTC()
		expires := issued.Add(15 * 24 * time.Hour)
		reference, err := nextQuoteRef(ctx, tx, campaign.BusinessYear(issued))
		if err != nil {
			return err
		}
		var quoteVersion int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) + 1 FROM quotations WHERE campaign_id=$1::uuid`, campaignID).Scan(&quoteVersion); err != nil {
			return err
		}
		billRaw, _ := json.Marshal(snapBilling(view.Billing))
		calcRaw, _ := json.Marshal(map[string]any{
			"giftSubtotalPaise": result.GiftSubtotalPaise, "deliveryPaise": result.DeliveryPaise,
			"taxablePaise": result.TaxablePaise, "rateBps": result.RateBps, "taxPaise": result.TaxPaise,
			"totalPaise": result.TotalPaise, "policy": pricing.TaxPolicy, "deliveryTaxable": pricing.DeliveryTaxable,
			"rounding": pricing.Rounding, "profile": pricing.Profile, "version": pricing.Version,
		})
		supplierRaw, _ := json.Marshal(pricing.Supplier)
		err = tx.QueryRow(ctx, `
			INSERT INTO quotations (
			  company_id, campaign_id, reference, version, currency, gift_subtotal_paise, delivery_paise,
			  taxable_paise, rate_bps, tax_paise, total_paise, recipient_count, delivery_mode, campaign_ref,
			  campaign_name, company_name, po_number, pricing_profile, pricing_version, tax_label, rounding,
			  billing, calculation, supplier, issued_at, expires_at, created_by
			) VALUES (
			  $1::uuid, $2::uuid, $3, $4, 'INR', $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
			  $21::jsonb, $22::jsonb, $23::jsonb, $24, $25, $26::uuid
			) RETURNING id::text
		`, companyID, campaignID, reference, quoteVersion, result.GiftSubtotalPaise, result.DeliveryPaise,
			result.TaxablePaise, result.RateBps, result.TaxPaise, result.TotalPaise, len(priced.Entitlements),
			priced.Campaign.DeliveryMode, priced.Campaign.PublicRef, priced.Campaign.Name, priced.CompanyName,
			view.Billing.PONumber, pricing.Profile, pricing.Version, pricing.taxLabel(), pricing.Rounding,
			billRaw, calcRaw, supplierRaw, issued, expires, userID).Scan(&quoteID)
		if err != nil {
			return err
		}
		if err := insertLines(ctx, tx, quoteID, priced, *result, pricing.taxLabel()); err != nil {
			return err
		}
		for _, item := range priced.Entitlements {
			if _, err := tx.Exec(ctx, `
				INSERT INTO quotation_entitlements (quotation_id, recipient_id, band_id, band_label, amount_paise)
				VALUES ($1::uuid, $2::uuid, NULLIF($3,'')::uuid, $4, $5)
			`, quoteID, item.RecipientID, item.BandID, item.BandLabel, item.AmountPaise); err != nil {
				return err
			}
		}
		for _, product := range priced.Products {
			if _, err := tx.Exec(ctx, `
				INSERT INTO quotation_products (quotation_id, product_id, band_id, name, band_label, campaign_price_paise, in_stock)
				VALUES ($1::uuid, $2::uuid, NULLIF($3,'')::uuid, $4, $5, $6, $7)
			`, quoteID, product.ID, product.BandID, product.Name, product.BandLabel, product.PricePaise, product.InStock); err != nil {
				return err
			}
		}
		token, sum, err := newToken()
		if err != nil {
			return err
		}
		sealed, err := sealToken(s.secret, token)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_capabilities (quotation_id, company_id, token_hash, token_sealed, expires_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)
		`, quoteID, companyID, sum, sealed, expires); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE campaigns SET status='awaiting_payment', version=version+1, current_step='payment', updated_by=$3::uuid
			WHERE id=$1::uuid AND company_id=$2::uuid AND status='draft' AND version=$4
		`, campaignID, companyID, userID, version)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(http.StatusConflict, "conflict", "This draft changed in another session. Refresh and continue from the saved copy.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_idempotency (company_id, idempotency_key, request_hash, quotation_id)
			VALUES ($1::uuid, $2, $3, $4::uuid)
		`, companyID, idemKey, hash, quoteID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, userID, companyID, "campaign.submitted", campaignID, requestID, map[string]any{"quotationId": quoteID, "totalPaise": result.TotalPaise}); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, userID, companyID, "quotation.created", quoteID, requestID, map[string]any{"version": quoteVersion}); err != nil {
			return err
		}
		summary := "Campaign " + priced.Campaign.PublicRef + " was submitted and is awaiting payment."
		if _, err := tx.Exec(ctx, `
			INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
			VALUES ('campaign.submitted', 'campaign', $1, $2, '/internal/admin/quotations', $3::uuid)
			ON CONFLICT (event_type, entity_id) DO NOTHING
		`, campaignID, summary, companyID); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]string{"entityId": campaignID})
		_, err = tx.Exec(ctx, `INSERT INTO outbox (company_id, event_type, payload) VALUES ($1::uuid, 'campaign.submitted', $2::jsonb)`, companyID, payload)
		return err
	})
	if err != nil {
		return Quote{}, err
	}
	return s.Get(ctx, userID, companyID, quoteID)
}

func (s *Service) matchReplay(ctx context.Context, tx pgx.Tx, companyID, key, hash string) (string, error) {
	var stored, id string
	err := tx.QueryRow(ctx, `SELECT request_hash, quotation_id::text FROM finance_idempotency WHERE company_id=$1::uuid AND idempotency_key=$2`, companyID, key).Scan(&stored, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fail(http.StatusConflict, "conflict", "This campaign has already been submitted.")
	}
	if err != nil {
		return "", err
	}
	if stored != hash {
		return "", fail(http.StatusConflict, "idempotency_conflict", "This submission key was already used for a different quotation.")
	}
	return id, nil
}

func (s *Service) Get(ctx context.Context, userID, companyID, quoteID string) (Quote, error) {
	role, err := s.role(ctx, s.pool, userID, companyID, false)
	if err != nil {
		return Quote{}, err
	}
	if err := s.expireIfNeeded(ctx, companyID, quoteID); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Quote{}, err
	}
	return s.loadQuote(ctx, s.pool, companyID, quoteID, role != "viewer", role != "viewer")
}

func (s *Service) List(ctx context.Context, userID, companyID, campaignID string) ([]Quote, error) {
	if _, err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id::text FROM quotations WHERE company_id=$1::uuid AND campaign_id=$2::uuid ORDER BY version`, companyID, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Quote{}
	for _, id := range ids {
		item, err := s.Get(ctx, userID, companyID, id)
		if err != nil {
			return nil, err
		}
		item.FinancePath = ""
		out = append(out, item)
	}
	return out, nil
}

func (s *Service) PDF(ctx context.Context, userID, companyID, quoteID string) ([]byte, string, error) {
	quote, err := s.Get(ctx, userID, companyID, quoteID)
	if err != nil {
		return nil, "", err
	}
	if _, err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return nil, "", err
	}
	role, _ := s.role(ctx, s.pool, userID, companyID, false)
	if role == "viewer" {
		quote.FinancePath = ""
		quote.Billing.GSTIN = ""
	}
	body, err := s.renderQuote(ctx, quote, false)
	return body, quote.Reference, err
}

func (s *Service) DraftPDF(ctx context.Context, userID, companyID, campaignID string) ([]byte, error) {
	if _, err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return nil, err
	}
	view, result, _, pricing, err := s.preview(ctx, s.pool, companyID, campaignID, nil)
	if err != nil {
		return nil, err
	}
	if result == nil {
		code := view.Breakdown.ConfigurationCode
		if code == "" {
			code = "pricing_configuration_required"
		}
		return nil, fail(http.StatusUnprocessableEntity, code, view.Breakdown.ConfigurationMessage)
	}
	doc := documentFrom(view, pricing.Supplier, result, true, "")
	body, _, err := Render(doc)
	return body, err
}

func (s *Service) RegenerateLink(ctx context.Context, userID, companyID, quoteID, requestID string) (Quote, error) {
	var id string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.role(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		var lifecycle, campaignID string
		var expires time.Time
		err := tx.QueryRow(ctx, `SELECT lifecycle_status, expires_at, campaign_id::text FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, quoteID, companyID).Scan(&lifecycle, &expires, &campaignID)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if lifecycle != "issued" || !s.now().UTC().Before(expires) {
			return fail(http.StatusConflict, "quotation_inactive", "Only a current quotation can have a new finance link.")
		}
		if blocked, err := s.paymentBlock(ctx, tx, quoteID); err != nil || blocked != "" {
			if err != nil {
				return err
			}
			return fail(http.StatusConflict, "payment_in_flight", "A payment may be in progress. Edit and link changes stay blocked until it is reconciled.")
		}
		now := s.now().UTC()
		if _, err := tx.Exec(ctx, `UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID, now); err != nil {
			return err
		}
		token, sum, err := newToken()
		if err != nil {
			return err
		}
		sealed, err := sealToken(s.secret, token)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_capabilities (quotation_id, company_id, token_hash, token_sealed, expires_at)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5)
		`, quoteID, companyID, sum, sealed, expires); err != nil {
			return err
		}
		id = quoteID
		return s.audit(ctx, tx, userID, companyID, "finance_link.regenerated", quoteID, requestID, map[string]any{"effect": "previous link stopped"})
	})
	if err != nil {
		return Quote{}, err
	}
	quote, err := s.Get(ctx, userID, companyID, id)
	if err != nil {
		return Quote{}, err
	}
	quote.Copy = "The previous finance link no longer works, including links already printed on downloaded quotations. Send the new link."
	return quote, nil
}

func (s *Service) ReturnToDraft(ctx context.Context, userID, companyID, campaignID, requestID string, version int, confirm bool) error {
	if !confirm {
		return &platform.ValidationError{Fields: map[string]string{"confirm": "Confirm that the active quotation and finance link will be cancelled."}}
	}
	var issuedID string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text FROM quotations
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND lifecycle_status='issued'
		ORDER BY version DESC LIMIT 1
	`, campaignID, companyID).Scan(&issuedID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && s.gate != nil {
		if err := s.gate.ReconcileBeforeEdit(ctx, companyID, issuedID); err != nil {
			var coded interface {
				GateFailure() (int, string, string)
			}
			if errors.As(err, &coded) {
				status, code, message := coded.GateFailure()
				return fail(status, code, message)
			}
			return err
		}
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.role(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		var status string
		var current int
		err := tx.QueryRow(ctx, `SELECT status, version FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, campaignID, companyID).Scan(&status, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "awaiting_payment" {
			return fail(http.StatusConflict, "conflict", "Only an unpaid campaign can return to draft.")
		}
		if current != version {
			return fail(http.StatusConflict, "conflict", "This campaign changed in another session. Refresh and continue from the saved copy.")
		}
		var quoteID, lifecycle string
		var expires time.Time
		err = tx.QueryRow(ctx, `
			SELECT id::text, lifecycle_status, expires_at FROM quotations
			WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND lifecycle_status IN ('issued', 'expired')
			ORDER BY version DESC LIMIT 1 FOR UPDATE
		`, campaignID, companyID).Scan(&quoteID, &lifecycle, &expires)
		if err != nil {
			return err
		}
		if blocked, err := s.paymentBlock(ctx, tx, quoteID); err != nil || blocked != "" {
			if err != nil {
				return err
			}
			return fail(http.StatusConflict, blocked, "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
		}
		now := s.now().UTC()
		if lifecycle == "issued" && s.now().UTC().Before(expires) {
			if _, err := tx.Exec(ctx, `UPDATE quotations SET lifecycle_status='cancelled', lifecycle_changed_at=$2, cancel_reason='unpaid_edit' WHERE id=$1::uuid`, quoteID, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID, now); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE campaigns SET status='draft', version=version+1, current_step='billing', updated_by=$3::uuid
			WHERE id=$1::uuid AND company_id=$2::uuid AND status='awaiting_payment' AND version=$4
		`, campaignID, companyID, userID, version)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(http.StatusConflict, "conflict", "This campaign changed in another session. Refresh and continue from the saved copy.")
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.returned_to_draft", campaignID, requestID, map[string]any{"quotationId": quoteID})
	})
}

func (s *Service) Finance(ctx context.Context, token string) (FinanceView, error) {
	quote, status, err := s.financeQuote(ctx, token)
	if err != nil {
		return FinanceView{}, err
	}
	view := FinanceView{
		CompanyName: quote.CompanyName, BillingName: quote.Billing.LegalName, CampaignRef: quote.CampaignRef,
		Reference: quote.Reference, Version: quote.Version, RecipientCount: quote.RecipientCount,
		GiftSubtotalPaise: quote.GiftSubtotalPaise, DeliveryPaise: quote.DeliveryPaise, TaxLabel: quote.TaxLabel,
		TaxPaise: quote.TaxPaise, TotalPaise: quote.TotalPaise, Currency: "INR", EffectiveStatus: status,
		PaymentStatus: quote.PaymentStatus, Payable: status == "issued" && quote.PaymentStatus == "awaiting_payment",
		ExpiresLabel: quote.ExpiresLabel, Disclosure: quote.Disclosure, Copy: NoPlatformFee,
		Message: financeMessage(status),
	}
	return view, nil
}

func (s *Service) FinancePDF(ctx context.Context, token string) ([]byte, string, error) {
	quote, status, err := s.financeQuote(ctx, token)
	if err != nil {
		return nil, "", err
	}
	quote.FinancePath = ""
	if status != "issued" {
		quote.Payable = false
	}
	body, err := s.renderQuote(ctx, quote, true)
	return body, quote.Reference, err
}

func (s *Service) AdminQuotes(ctx context.Context, userID string) ([]AdminQuote, error) {
	if err := s.requireAdmin(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT q.id::text, q.reference, q.version, q.company_name, q.campaign_ref, q.total_paise, q.lifecycle_status, q.expires_at
		FROM quotations q ORDER BY q.issued_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminQuote{}
	for rows.Next() {
		var item AdminQuote
		var expires time.Time
		if err := rows.Scan(&item.ID, &item.Reference, &item.Version, &item.CompanyName, &item.CampaignRef, &item.TotalPaise, &item.EffectiveStatus, &expires); err != nil {
			return nil, err
		}
		if item.EffectiveStatus == "issued" && !s.now().UTC().Before(expires) {
			item.EffectiveStatus = "expired"
		}
		item.ExpiresLabel = labelTime(expires)
		item.PaymentStatus = "awaiting_payment"
		_ = s.pool.QueryRow(ctx, `
			SELECT CASE
			  WHEN EXISTS (SELECT 1 FROM payment_captures c WHERE c.quotation_id=q.id AND c.effective) THEN 'paid'
			  WHEN EXISTS (SELECT 1 FROM payment_exceptions e WHERE e.quotation_id=q.id AND e.status='open') THEN 'review'
			  WHEN EXISTS (SELECT 1 FROM payment_operations o WHERE o.quotation_id=q.id AND o.status IN ('pending','uncertain','reserving','review')) THEN 'pending'
			  WHEN EXISTS (SELECT 1 FROM payment_operations o WHERE o.quotation_id=q.id AND o.status='failed') THEN 'failed'
			  ELSE 'awaiting_payment' END
			FROM quotations q WHERE q.id=$1::uuid
		`, item.ID).Scan(&item.PaymentStatus)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Service) SavePricing(ctx context.Context, userID, requestID string, pricing Pricing) error {
	if err := s.requireAdmin(ctx, userID); err != nil {
		return err
	}
	if pricing.Rounding == "" {
		pricing.Rounding = "half_up"
	}
	if err := validatePricing(pricing, s.appEnv); err != nil {
		return err
	}
	raw, err := json.Marshal(pricing)
	if err != nil {
		return err
	}
	return s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO platform_settings (key, value) VALUES ($1, $2::jsonb)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
		`, pricingKey, raw); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, "", "pricing.updated", pricingKey, requestID, map[string]any{"profile": pricing.Profile, "version": pricing.Version, "taxPolicy": pricing.TaxPolicy})
	})
}

func (s *Service) Pricing(ctx context.Context, userID string) (Pricing, error) {
	if err := s.requireAdmin(ctx, userID); err != nil {
		return Pricing{}, err
	}
	return s.loadPricing(ctx, s.pool)
}

func (s *Service) requireAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id=$1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}

func (s *Service) financeQuote(ctx context.Context, token string) (Quote, string, error) {
	if len(token) < 40 {
		return Quote{}, "", fail(http.StatusNotFound, "finance_link_invalid", "This payment link is not valid.")
	}
	var quoteID, companyID string
	var revoked *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT quotation_id::text, company_id::text, revoked_at
		FROM finance_capabilities WHERE token_hash=$1
	`, hashToken(token)).Scan(&quoteID, &companyID, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return Quote{}, "", fail(http.StatusNotFound, "finance_link_invalid", "This payment link is not valid.")
	}
	if err != nil {
		return Quote{}, "", err
	}
	if err := s.expireIfNeeded(ctx, companyID, quoteID); err != nil {
		return Quote{}, "", err
	}
	quote, err := s.loadQuote(ctx, s.pool, companyID, quoteID, false, false)
	if err != nil {
		return Quote{}, "", err
	}
	status := quote.EffectiveStatus
	if revoked != nil && status == "issued" {
		status = "revoked"
	}
	quote.FinancePath = ""
	quote.Payable = status == "issued" && quote.PaymentStatus == "awaiting_payment"
	return quote, status, nil
}

func (s *Service) expireIfNeeded(ctx context.Context, companyID, quoteID string) error {
	now := s.now().UTC()
	return s.tx(ctx, func(tx pgx.Tx) error {
		var lifecycle string
		var expires time.Time
		err := tx.QueryRow(ctx, `SELECT lifecycle_status, expires_at FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, quoteID, companyID).Scan(&lifecycle, &expires)
		if err != nil {
			return err
		}
		if lifecycle == "issued" && !now.Before(expires) {
			if _, err := tx.Exec(ctx, `UPDATE quotations SET lifecycle_status='expired', lifecycle_changed_at=$2 WHERE id=$1::uuid`, quoteID, now); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID, now)
			return err
		}
		return nil
	})
}

func (s *Service) paymentBlock(ctx context.Context, q rowQuery, quoteID string) (string, error) {
	var status string
	err := q.QueryRow(ctx, `
		SELECT status FROM payment_operations
		WHERE quotation_id=$1::uuid AND status IN ('pending', 'captured', 'reserving', 'uncertain', 'review')
		ORDER BY CASE status WHEN 'captured' THEN 0 WHEN 'review' THEN 1 ELSE 2 END, created_at DESC
		LIMIT 1
	`, quoteID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if status == "captured" {
		return "payment_recorded", nil
	}
	return "payment_in_flight", nil
}

func (s *Service) loadQuote(ctx context.Context, q rowQuery, companyID, quoteID string, withLink, withGSTIN bool) (Quote, error) {
	var item Quote
	var billingRaw []byte
	var supplierRaw []byte
	var issued, expires time.Time
	var profile string
	err := q.QueryRow(ctx, `
		SELECT id::text, campaign_id::text, reference, version, lifecycle_status, currency, gift_subtotal_paise,
		  delivery_paise, taxable_paise, rate_bps, tax_paise, total_paise, tax_label, pricing_profile,
		  billing, supplier, company_name, campaign_ref, campaign_name, recipient_count, delivery_mode,
		  issued_at, expires_at
		FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid
	`, quoteID, companyID).Scan(
		&item.ID, &item.CampaignID, &item.Reference, &item.Version, &item.Lifecycle, &item.Currency, &item.GiftSubtotalPaise,
		&item.DeliveryPaise, &item.TaxablePaise, &item.RateBps, &item.TaxPaise, &item.TotalPaise, &item.TaxLabel, &profile,
		&billingRaw, &supplierRaw, &item.CompanyName, &item.CampaignRef, &item.CampaignName, &item.RecipientCount, &item.DeliveryMode,
		&issued, &expires,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Quote{}, platform.ErrNotFound
	}
	if err != nil {
		return Quote{}, err
	}
	_ = json.Unmarshal(billingRaw, &item.Billing)
	if !withGSTIN {
		item.Billing.GSTIN = ""
	}
	item.Profile = profile
	if profile == "local_fixture" {
		item.Disclosure = LocalFixturePricing().disclosure()
	}
	item.IssuedAt = issued.UTC().Format(time.RFC3339)
	item.ExpiresAt = expires.UTC().Format(time.RFC3339)
	item.IssuedLabel = labelTime(issued)
	item.ExpiresLabel = labelTime(expires)
	item.EffectiveStatus = item.Lifecycle
	if item.Lifecycle == "issued" && !s.now().UTC().Before(expires) {
		item.EffectiveStatus = "expired"
	}
	item.Copy = NoPlatformFee
	item.PaymentStatus = "awaiting_payment"
	if blocked, err := s.paymentBlock(ctx, q, quoteID); err == nil && blocked == "payment_recorded" {
		item.PaymentStatus = "paid"
	} else if blocked == "payment_in_flight" {
		item.PaymentStatus = "pending"
	}
	var failed bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_operations WHERE quotation_id=$1::uuid AND status='failed')`, quoteID).Scan(&failed); err == nil && failed && item.PaymentStatus == "awaiting_payment" {
		item.PaymentStatus = "failed"
	}
	item.Payable = item.EffectiveStatus == "issued" && item.PaymentStatus == "awaiting_payment"
	item.Bands = []campaign.BandTotal{}
	rows, err := q.Query(ctx, `SELECT label, quantity, amount_paise FROM quotation_lines WHERE quotation_id=$1::uuid AND kind='band' ORDER BY sort_order`, quoteID)
	if err != nil {
		return Quote{}, err
	}
	for rows.Next() {
		var band campaign.BandTotal
		if err := rows.Scan(&band.Label, &band.RecipientCount, &band.TotalPaise); err != nil {
			return Quote{}, err
		}
		item.Bands = append(item.Bands, band)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Quote{}, err
	}
	rows.Close()
	products, err := q.Query(ctx, `
		SELECT qp.product_id::text, qp.name, qp.band_label, qp.campaign_price_paise, qp.in_stock, p.in_stock
		FROM quotation_products qp JOIN products p ON p.id = qp.product_id
		WHERE qp.quotation_id=$1::uuid ORDER BY qp.name
	`, quoteID)
	if err != nil {
		return Quote{}, err
	}
	for products.Next() {
		var product QuoteProduct
		var live bool
		if err := products.Scan(&product.ID, &product.Name, &product.BandLabel, &product.PricePaise, &product.InStock, &live); err != nil {
			return Quote{}, err
		}
		product.LiveInStock = &live
		item.Products = append(item.Products, product)
	}
	if err := products.Err(); err != nil {
		products.Close()
		return Quote{}, err
	}
	products.Close()
	if item.Products == nil {
		item.Products = []QuoteProduct{}
	}
	if withLink && item.EffectiveStatus == "issued" {
		var sealed []byte
		err := q.QueryRow(ctx, `
			SELECT token_sealed FROM finance_capabilities
			WHERE quotation_id=$1::uuid AND revoked_at IS NULL AND token_sealed IS NOT NULL
			ORDER BY created_at DESC LIMIT 1
		`, quoteID).Scan(&sealed)
		if err == nil && len(sealed) > 0 {
			if token, err := openToken(s.secret, sealed); err == nil {
				item.FinancePath = "/pay/" + token
			}
		}
	}
	_ = supplierRaw
	return item, nil
}

func (s *Service) renderQuote(ctx context.Context, quote Quote, finance bool) ([]byte, error) {
	var supplierRaw []byte
	if err := s.pool.QueryRow(ctx, `SELECT supplier FROM quotations WHERE id=$1::uuid`, quote.ID).Scan(&supplierRaw); err != nil {
		return nil, err
	}
	var supplier Supplier
	if err := json.Unmarshal(supplierRaw, &supplier); err != nil {
		return nil, err
	}
	_ = finance
	url := ""
	if quote.FinancePath != "" && quote.EffectiveStatus == "issued" {
		url = s.origin + quote.FinancePath
	}
	bands := make([]BandLine, 0, len(quote.Bands))
	for _, band := range quote.Bands {
		bands = append(bands, BandLine{Label: band.Label, Count: band.RecipientCount, Amount: band.TotalPaise})
	}
	doc := Document{
		Draft: false, Supplier: supplier, Billing: quote.Billing, CompanyName: quote.CompanyName,
		CampaignRef: quote.CampaignRef, CampaignName: quote.CampaignName, Reference: quote.Reference,
		Version: quote.Version, IssuedLabel: quote.IssuedLabel, ExpiresLabel: quote.ExpiresLabel,
		PONumber: quote.Billing.PONumber, RecipientCount: quote.RecipientCount, Bands: bands,
		GiftSubtotal: quote.GiftSubtotalPaise, Delivery: quote.DeliveryPaise, TaxLabel: quote.TaxLabel,
		Tax: quote.TaxPaise, Total: quote.TotalPaise, DeliveryMode: quote.DeliveryMode, PaymentURL: url,
		Notes: []string{"Payment capture is not part of this document."},
	}
	if quote.EffectiveStatus != "issued" {
		doc.PaymentURL = ""
		doc.Notes = append(doc.Notes, "Status: "+quote.EffectiveStatus)
	}
	body, _, err := Render(doc)
	return body, err
}

func documentFrom(view Preview, supplier Supplier, result *Result, draft bool, paymentURL string) Document {
	bands := make([]BandLine, 0, len(view.Breakdown.Bands))
	for _, band := range view.Breakdown.Bands {
		bands = append(bands, BandLine{Label: band.Label, Count: band.RecipientCount, Amount: band.TotalPaise})
	}
	return Document{
		Draft: draft, Supplier: supplier, Billing: view.Billing, CompanyName: view.CompanyName,
		CampaignRef: view.Campaign.PublicRef, CampaignName: view.Campaign.Name, IssuedLabel: "Draft",
		ExpiresLabel: "Not issued", PONumber: view.Billing.PONumber, RecipientCount: view.Campaign.ParticipantCount,
		Bands: bands, GiftSubtotal: result.GiftSubtotalPaise, Delivery: result.DeliveryPaise,
		TaxLabel: view.Breakdown.TaxLabel, Tax: result.TaxPaise, Total: result.TotalPaise,
		DeliveryMode: view.Campaign.DeliveryMode, PaymentURL: paymentURL,
	}
}

func insertLines(ctx context.Context, tx pgx.Tx, quoteID string, priced campaign.PricedDraft, result Result, taxLabel string) error {
	order := 0
	bands := append([]campaign.BandTotal(nil), priced.Bands...)
	sort.Slice(bands, func(i, j int) bool { return bands[i].Label < bands[j].Label })
	for _, band := range bands {
		unit := band.TotalPaise
		if band.RecipientCount > 0 {
			unit = band.TotalPaise / int64(band.RecipientCount)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO quotation_lines (quotation_id, kind, label, quantity, unit_paise, amount_paise, sort_order)
			VALUES ($1::uuid, 'band', $2, $3, $4, $5, $6)
		`, quoteID, band.Label, band.RecipientCount, unit, band.TotalPaise, order); err != nil {
			return err
		}
		order++
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO quotation_lines (quotation_id, kind, label, quantity, unit_paise, amount_paise, sort_order)
		VALUES ($1::uuid, 'delivery', 'Delivery', 1, $2, $2, $3)
	`, quoteID, result.DeliveryPaise, order); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO quotation_lines (quotation_id, kind, label, quantity, unit_paise, amount_paise, sort_order)
		VALUES ($1::uuid, 'tax', $2, 1, $3, $3, $4)
	`, quoteID, taxLabel, result.TaxPaise, order+1); err != nil {
		return err
	}
	return nil
}

func nextQuoteRef(ctx context.Context, tx pgx.Tx, year int) (string, error) {
	var n int
	err := tx.QueryRow(ctx, `
		INSERT INTO quotation_reference_counters (business_year, last_number)
		VALUES ($1, 1)
		ON CONFLICT (business_year) DO UPDATE SET last_number = quotation_reference_counters.last_number + 1
		RETURNING last_number
	`, year).Scan(&n)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("QTE-%d-%03d", year, n), nil
}

func snapBilling(bill Billing) Billing {
	bill.SaveAsDefault = false
	bill.Version = 0
	return bill
}

func requestHash(campaignID string, version int, revision string, bill Billing) string {
	raw := fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s|%s|%s|%s", campaignID, version, revision, bill.LegalName, bill.Line1, bill.City, bill.State, bill.PIN, bill.GSTIN, bill.PONumber)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func fingerprint(priced campaign.PricedDraft, pricing Pricing, billing Billing, result *Result, code string) string {
	var b []byte
	add := func(format string, args ...any) {
		b = append(b, fmt.Sprintf(format, args...)...)
		b = append(b, '\n')
	}
	add("c:%s:%d:%s", priced.Campaign.ID, priced.Campaign.Version, priced.Campaign.DeliveryMode)
	add("p:%s:%d:%s:%t", pricing.Profile, pricing.Version, pricing.TaxPolicy, pricing.DeliveryTaxable)
	if pricing.RateBps != nil {
		add("r:%d", *pricing.RateBps)
	}
	if pricing.IndividualPaise != nil {
		add("i:%d:%t", *pricing.IndividualPaise, pricing.IndividualZero)
	}
	if pricing.OfficePaise != nil {
		add("o:%d:%t", *pricing.OfficePaise, pricing.OfficeZero)
	}
	ents := append([]campaign.FrozenEntitlement(nil), priced.Entitlements...)
	sort.Slice(ents, func(i, j int) bool { return ents[i].RecipientID < ents[j].RecipientID })
	for _, item := range ents {
		add("e:%s:%s:%d", item.RecipientID, item.BandID, item.AmountPaise)
	}
	products := append([]campaign.FrozenProduct(nil), priced.Products...)
	sort.Slice(products, func(i, j int) bool { return products[i].ID < products[j].ID })
	for _, product := range products {
		stock := 0
		if product.InStock {
			stock = 1
		}
		add("g:%s:%d:%d", product.ID, product.PricePaise, stock)
	}
	add("b:%s|%s|%s|%s|%s|%s|%s", billing.LegalName, billing.Line1, billing.City, billing.State, billing.PIN, billing.GSTIN, billing.PONumber)
	if result != nil {
		add("t:%d:%d:%d", result.GiftSubtotalPaise, result.DeliveryPaise, result.TotalPaise)
	} else {
		add("x:%s", code)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func labelTime(t time.Time) string {
	return t.In(platform.BusinessLocation).Format("2 Jan 2006, 15:04 MST")
}

func financeMessage(status string) string {
	switch status {
	case "issued":
		return "This quotation is waiting for payment."
	case "settled":
		return "Payment is confirmed. This link cannot start another payment."
	case "expired":
		return "This quotation has expired. Ask HR for a new quotation."
	case "cancelled":
		return "This quotation was cancelled."
	case "superseded":
		return "This quotation was replaced."
	case "revoked":
		return "This payment link has been replaced. Ask HR for the current link."
	default:
		return "This payment link is not valid."
	}
}
