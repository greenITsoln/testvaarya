package participation

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/finance"
	"varyaa/api/internal/platform"
)

// LateMember is one additional recipient. The band amount comes from the catalogue.
type LateMember struct {
	RecipientID string `json:"recipientId"`
	BandID      string `json:"bandId"`
}

// LateInput adds late joiners and prices an incremental quotation.
type LateInput struct {
	Version             int          `json:"version"`
	Members             []LateMember `json:"members"`
	ConfirmGiftReview   bool         `json:"confirmGiftReview"`
	CalculationRevision string       `json:"calculationRevision"`
	Confirm             bool         `json:"confirm"`
	TotalPaise          int64        `json:"totalPaise,omitempty"`
}

// LatePreview is the server calculation for one funding batch.
type LatePreview struct {
	GiftSubtotalPaise int64        `json:"giftSubtotalPaise"`
	DeliveryPaise     int64        `json:"deliveryPaise"`
	TaxPaise          int64        `json:"taxPaise"`
	TotalPaise        int64        `json:"totalPaise"`
	Revision          string       `json:"revision"`
	Currency          string       `json:"currency"`
	Disclosure        string       `json:"disclosure"`
	Members           []LateMember `json:"members"`
	Bands             []BandChoice `json:"bands"`
}

// PreviewLateJoiners prices additional people without writing a quotation.
func (s *Service) PreviewLateJoiners(ctx context.Context, userID, companyID, campaignID string, in LateInput) (LatePreview, error) {
	if err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return LatePreview{}, err
	}
	row, err := s.lockCampaign(ctx, s.pool, companyID, campaignID)
	if err != nil {
		return LatePreview{}, err
	}
	if err := changeable(row, s.nowUTC()); err != nil {
		return LatePreview{}, err
	}
	members, _, err := s.priceMembers(ctx, s.pool, companyID, campaignID, row, in, false)
	if err != nil {
		return LatePreview{}, err
	}
	amounts := memberAmounts(members)
	result, pricing, err := s.finance.PriceIncremental(ctx, s.pool, companyID, campaignID, amounts)
	if err != nil {
		return LatePreview{}, err
	}
	view, err := s.load(ctx, s.pool, companyID, campaignID)
	if err != nil {
		return LatePreview{}, err
	}
	return LatePreview{
		GiftSubtotalPaise: result.GiftSubtotalPaise, DeliveryPaise: result.DeliveryPaise,
		TaxPaise: result.TaxPaise, TotalPaise: result.TotalPaise, Currency: "INR",
		Revision: revisionOf(members, result, pricing.Version, *row.Deadline), Disclosure: pricingDisclosure(pricing),
		Members: in.Members, Bands: view.Bands,
	}, nil
}

// AddLateJoiners records pending participants and an incremental quotation.
func (s *Service) AddLateJoiners(ctx context.Context, userID, companyID, campaignID, requestID, idemKey, rawCookie string, in LateInput) (View, error) {
	if !in.Confirm {
		return View{}, invalid(map[string]string{"confirm": "Confirm the additional quotation."})
	}
	if len(idemKey) < 8 || len(idemKey) > 80 {
		return View{}, fail(http.StatusBadRequest, "invalid_request", "Idempotency-Key is required.")
	}
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if err := s.role(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if err := s.fresh(ctx, rawCookie); err != nil {
			return err
		}
		row, err := s.lockCampaign(ctx, tx, companyID, campaignID)
		if err != nil {
			return err
		}
		if err := changeable(row, s.nowUTC()); err != nil {
			return err
		}
		if row.Version != in.Version {
			return fail(http.StatusConflict, "conflict", "This campaign changed in another session. Refresh and try again.")
		}
		members, products, err := s.priceMembers(ctx, tx, companyID, campaignID, row, in, true)
		if err != nil {
			return err
		}
		amounts := memberAmounts(members)
		result, pricing, err := s.finance.PriceIncremental(ctx, tx, companyID, campaignID, amounts)
		if err != nil {
			return err
		}
		revision := revisionOf(members, result, pricing.Version, *row.Deadline)
		if in.CalculationRevision == "" || in.CalculationRevision != revision {
			return fail(http.StatusConflict, "calculation_conflict", "The additional quotation changed. Review the updated total.")
		}
		var existingQuote, existingHash string
		err = tx.QueryRow(ctx, `SELECT COALESCE(quotation_id::text, ''), request_hash FROM funding_batches WHERE company_id=$1::uuid AND idempotency_key=$2`, companyID, idemKey).Scan(&existingQuote, &existingHash)
		if err == nil {
			if existingHash != revision {
				return fail(http.StatusConflict, "idempotency_conflict", "This funding key was already used for a different batch.")
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var batchID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO funding_batches (company_id, campaign_id, status, idempotency_key, request_hash, created_by)
			VALUES ($1::uuid, $2::uuid, 'quoted', $3, $4, $5::uuid) RETURNING id::text
		`, companyID, campaignID, idemKey, revision, userID).Scan(&batchID); err != nil {
			return err
		}
		for _, member := range members {
			if _, err := tx.Exec(ctx, `
				INSERT INTO campaign_participants (campaign_id, company_id, recipient_id, override_band_id, lifecycle, funding_batch_id)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 'pending_funding', $5::uuid)
			`, campaignID, companyID, member.RecipientID, member.BandID, batchID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO funding_batch_members (batch_id, recipient_id, band_id, amount_paise)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4)
			`, batchID, member.RecipientID, member.BandID, member.Amount); err != nil {
				return err
			}
		}
		quoteID, _, err := s.finance.IssueIncremental(ctx, tx, companyID, campaignID, finance.IncrementalRequest{
			Members: toFinance(members), Products: products, Deadline: *row.Deadline, ActorID: userID, RequestID: requestID,
		})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE funding_batches SET quotation_id=$2::uuid WHERE id=$1::uuid`, batchID, quoteID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET version=version+1, updated_by=$2::uuid WHERE id=$1::uuid`, campaignID, userID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, userID, companyID, "participation.late_joiners_added", "campaign", campaignID, requestID, map[string]any{
			"quotationId": quoteID, "recipients": len(members), "totalPaise": result.TotalPaise,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "participation.added", "quotation", quoteID, "Late joiners are waiting for additional payment.", companyID)
	})
	if err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) priceMembers(ctx context.Context, q rowQuery, companyID, campaignID string, row campaignRow, in LateInput, writing bool) ([]pricedMember, []finance.IncrementalProduct, error) {
	if len(in.Members) == 0 {
		return nil, nil, invalid(map[string]string{"members": "Add at least one recipient."})
	}
	seen := map[string]struct{}{}
	var members []pricedMember
	var products []finance.IncrementalProduct
	productSeen := map[string]struct{}{}
	for _, item := range in.Members {
		if _, ok := seen[item.RecipientID]; ok {
			return nil, nil, invalid(map[string]string{"members": "A recipient was listed twice."})
		}
		seen[item.RecipientID] = struct{}{}
		var active bool
		err := q.QueryRow(ctx, `SELECT active FROM recipients WHERE id=$1::uuid AND company_id=$2::uuid`, item.RecipientID, companyID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, platform.ErrNotFound
		}
		if err != nil {
			return nil, nil, err
		}
		if !active {
			return nil, nil, fail(http.StatusUnprocessableEntity, "inactive_recipient", "Choose an active recipient.")
		}
		var participating int
		if err := q.QueryRow(ctx, `
			SELECT count(*) FROM campaign_participants
			WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND lifecycle IN ('active', 'pending_funding')
		`, campaignID, item.RecipientID).Scan(&participating); err != nil {
			return nil, nil, err
		}
		if participating > 0 {
			return nil, nil, fail(http.StatusConflict, "already_participating", "That person is already in this campaign.")
		}
		var label string
		var amount int64
		var bandActive bool
		err = q.QueryRow(ctx, `SELECT label, amount_paise, active FROM budget_bands WHERE id=$1::uuid`, item.BandID).Scan(&label, &amount, &bandActive)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !bandActive) {
			return nil, nil, invalid(map[string]string{"bandId": "Choose an active budget band."})
		}
		if err != nil {
			return nil, nil, err
		}
		count, pooled, err := s.giftCount(ctx, q, campaignID, item.BandID)
		if err != nil {
			return nil, nil, err
		}
		if count < 2 {
			return nil, nil, fail(http.StatusUnprocessableEntity, "insufficient_gifts", "Each new budget needs at least two eligible gifts.")
		}
		if !pooled && !in.ConfirmGiftReview {
			return nil, nil, fail(http.StatusUnprocessableEntity, "gift_review_required", "Review the gift collection for a budget band that is new to this campaign.")
		}
		members = append(members, pricedMember{RecipientID: item.RecipientID, BandID: item.BandID, BandLabel: label, Amount: amount})
		if !writing {
			continue
		}
		bandProducts, err := s.bandProducts(ctx, q, campaignID, item.BandID, pooled)
		if err != nil {
			return nil, nil, err
		}
		for _, product := range bandProducts {
			if _, ok := productSeen[product.ID]; ok {
				continue
			}
			productSeen[product.ID] = struct{}{}
			products = append(products, product)
		}
	}
	_ = row
	return members, products, nil
}

func (s *Service) bandProducts(ctx context.Context, q rowQuery, campaignID, bandID string, pooled bool) ([]finance.IncrementalProduct, error) {
	var query string
	if pooled {
		query = `
			SELECT qp.product_id::text, qp.name, qp.band_id::text, qp.band_label, qp.campaign_price_paise, qp.in_stock
			FROM quotation_products qp
			JOIN quotations quote ON quote.id = qp.quotation_id
			WHERE quote.campaign_id=$1::uuid AND quote.purpose='initial' AND quote.lifecycle_status='settled' AND qp.band_id=$2::uuid
		`
	} else {
		query = `
			SELECT p.id::text, p.name, p.band_id::text, b.label, p.campaign_price_paise, p.in_stock
			FROM products p JOIN budget_bands b ON b.id = p.band_id
			WHERE p.band_id=$2::uuid AND p.active AND p.in_stock AND p.campaign_price_paise > 0
			  AND NOT EXISTS (SELECT 1 FROM campaign_gift_exclusions e WHERE e.campaign_id=$1::uuid AND e.product_id=p.id)
		`
	}
	rows, err := q.Query(ctx, query, campaignID, bandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var products []finance.IncrementalProduct
	for rows.Next() {
		var product finance.IncrementalProduct
		if err := rows.Scan(&product.ID, &product.Name, &product.BandID, &product.BandLabel, &product.PricePaise, &product.InStock); err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	return products, rows.Err()
}

func memberAmounts(members []pricedMember) []int64 {
	amounts := make([]int64, 0, len(members))
	for _, member := range members {
		amounts = append(amounts, member.Amount)
	}
	return amounts
}

func toFinance(members []pricedMember) []finance.IncrementalMember {
	out := make([]finance.IncrementalMember, 0, len(members))
	for _, member := range members {
		out = append(out, finance.IncrementalMember{RecipientID: member.RecipientID, BandID: member.BandID, BandLabel: member.BandLabel, AmountPaise: member.Amount})
	}
	return out
}

func pricingDisclosure(pricing finance.Pricing) string {
	if pricing.Profile == "local_fixture" {
		return "Local test pricing only. Delivery and GST figures are fictional until the client and CA approve them."
	}
	return ""
}
