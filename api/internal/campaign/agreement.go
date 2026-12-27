package campaign

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// FrozenEntitlement is one resolved recipient budget without contact details.
type FrozenEntitlement struct {
	RecipientID string
	BandID      string
	BandLabel   string
	AmountPaise int64
}

// FrozenProduct is one eligible gift and its current campaign price.
type FrozenProduct struct {
	ID         string
	Name       string
	BandID     string
	BandLabel  string
	PricePaise int64
	InStock    bool
}

// PricedDraft is the authoritative campaign state used to price a quotation.
type PricedDraft struct {
	Campaign     Campaign
	CompanyName  string
	OfficeLabel  string
	OfficeCity   string
	OfficePIN    string
	Bands        []BandTotal
	Entitlements []FrozenEntitlement
	Products     []FrozenProduct
	GiftSubtotal int64
}

// DraftForQuote loads readiness and resolved amounts from the pool.
func (s *Service) DraftForQuote(ctx context.Context, companyID, campaignID string) (Readiness, PricedDraft, error) {
	return s.draftForQuote(ctx, s.pool, companyID, campaignID)
}

// DraftForQuoteTx loads the same snapshot inside the caller's transaction.
func (s *Service) DraftForQuoteTx(ctx context.Context, tx pgx.Tx, companyID, campaignID string) (Readiness, PricedDraft, error) {
	return s.draftForQuote(ctx, tx, companyID, campaignID)
}

func (s *Service) draftForQuote(ctx context.Context, q rowQuery, companyID, campaignID string) (Readiness, PricedDraft, error) {
	ready, err := s.draftReadiness(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	item, err := s.load(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	var priced PricedDraft
	priced.Campaign = item
	if err := q.QueryRow(ctx, `SELECT display_name FROM companies WHERE id = $1::uuid`, companyID).Scan(&priced.CompanyName); err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	if item.OfficeID != "" {
		_ = q.QueryRow(ctx, `
			SELECT label, city, pin FROM company_offices WHERE id = $1::uuid AND company_id = $2::uuid
		`, item.OfficeID, companyID).Scan(&priced.OfficeLabel, &priced.OfficeCity, &priced.OfficePIN)
	}
	summary, err := s.summarize(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	priced.Bands = summary.Bands
	priced.GiftSubtotal = summary.GiftSubtotalPaise
	rows, err := s.resolvedRows(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	for _, row := range rows {
		if !row.active || !row.resolved.OK {
			continue
		}
		priced.Entitlements = append(priced.Entitlements, FrozenEntitlement{
			RecipientID: row.recipientID,
			BandID:      row.resolved.Band.ID,
			BandLabel:   row.resolved.Band.Label,
			AmountPaise: row.resolved.Band.Amount,
		})
	}
	if priced.Entitlements == nil {
		priced.Entitlements = []FrozenEntitlement{}
	}
	pool, err := s.giftPool(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, PricedDraft{}, err
	}
	for _, band := range pool.Bands {
		for _, product := range band.Products {
			if !product.Eligible {
				continue
			}
			priced.Products = append(priced.Products, FrozenProduct{
				ID: product.ID, Name: product.Name, BandID: product.BandID, BandLabel: product.BandLabel,
				PricePaise: product.CampaignPricePaise, InStock: product.InStock,
			})
		}
	}
	if priced.Products == nil {
		priced.Products = []FrozenProduct{}
	}
	return ready, priced, nil
}
