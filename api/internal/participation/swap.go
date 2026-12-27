package participation

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

// SwapInput replaces an unselected funded participant with another person at the same budget.
type SwapInput struct {
	Version         int    `json:"version"`
	FromRecipientID string `json:"fromRecipientId"`
	ToRecipientID   string `json:"toRecipientId"`
	Reason          string `json:"reason"`
}

// Swap moves the existing entitlement. It does not create a payment.
func (s *Service) Swap(ctx context.Context, userID, companyID, campaignID, requestID, rawCookie string, in SwapInput) (View, error) {
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return View{}, invalid(map[string]string{"reason": "Enter a short reason for the swap."})
	}
	if in.FromRecipientID == "" || in.ToRecipientID == "" || in.FromRecipientID == in.ToRecipientID {
		return View{}, invalid(map[string]string{"toRecipientId": "Choose a different recipient."})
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
		var fundedID, state, quoteID, purpose string
		var amount int64
		err = tx.QueryRow(ctx, `
			SELECT id::text, state, quotation_id::text, purpose, entitlement_paise
			FROM funded_participations
			WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND recipient_id=$3::uuid
			FOR UPDATE
		`, campaignID, companyID, in.FromRecipientID).Scan(&fundedID, &state, &quoteID, &purpose, &amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(http.StatusConflict, "not_funded", "Only a funded participant can be swapped.")
		}
		if err != nil {
			return err
		}
		if state == "selected" {
			return fail(http.StatusConflict, "selection_locked", "A confirmed gift cannot be swapped.")
		}
		if state != "funded" {
			return fail(http.StatusConflict, "not_funded", "This participant can no longer be swapped.")
		}
		var active bool
		var bandAmount int64
		var email, phone string
		err = tx.QueryRow(ctx, `
			SELECT r.active, COALESCE(b.amount_paise, 0), r.email_normalized, r.phone
			FROM recipients r
			LEFT JOIN budget_bands b ON b.id = r.band_id AND b.active
			WHERE r.id=$1::uuid AND r.company_id=$2::uuid
			FOR UPDATE OF r
		`, in.ToRecipientID, companyID).Scan(&active, &bandAmount, &email, &phone)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !active {
			return fail(http.StatusUnprocessableEntity, "inactive_recipient", "Choose an active recipient.")
		}
		if bandAmount != amount {
			return fail(http.StatusUnprocessableEntity, "different_budget", "The replacement must already be in the same budget band.")
		}
		var existing int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM campaign_participants
			WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND lifecycle IN ('active', 'pending_funding')
		`, campaignID, in.ToRecipientID).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return fail(http.StatusConflict, "already_participating", "That person is already in this campaign.")
		}
		var bandID string
		_ = tx.QueryRow(ctx, `SELECT COALESCE(band_id::text, '') FROM quotation_entitlements WHERE quotation_id=$1::uuid AND recipient_id=$2::uuid`, quoteID, in.FromRecipientID).Scan(&bandID)
		tag, err := tx.Exec(ctx, `UPDATE funded_participations SET state='superseded' WHERE id=$1::uuid AND state='funded'`, fundedID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(http.StatusConflict, "conflict", "This participant changed before the swap could finish.")
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaign_participants SET lifecycle='replaced' WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND lifecycle='active'
		`, campaignID, in.FromRecipientID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_participants (campaign_id, company_id, recipient_id, override_band_id, lifecycle)
			VALUES ($1::uuid, $2::uuid, $3::uuid, NULLIF($4, '')::uuid, 'active')
		`, campaignID, companyID, in.ToRecipientID, bandID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO funded_participations (campaign_id, company_id, recipient_id, quotation_id, entitlement_paise, purpose, state)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, 'funded')
		`, campaignID, companyID, in.ToRecipientID, quoteID, amount, purpose); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_contacts (campaign_id, company_id, recipient_id, email, phone, email_verified_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)
			ON CONFLICT (campaign_id, recipient_id) DO NOTHING
		`, campaignID, companyID, in.ToRecipientID, email, phone, s.nowUTC()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO participant_replacements (
			  company_id, campaign_id, from_recipient_id, to_recipient_id, entitlement_paise, quotation_id, actor_user_id, reason
			) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6::uuid, $7::uuid, $8)
		`, companyID, campaignID, in.FromRecipientID, in.ToRecipientID, amount, quoteID, userID, reason); err != nil {
			return err
		}
		var oldEmail string
		_ = tx.QueryRow(ctx, `
			SELECT COALESCE(cc.email, r.email_normalized)
			FROM recipients r
			LEFT JOIN campaign_contacts cc ON cc.campaign_id=$1::uuid AND cc.recipient_id=r.id
			WHERE r.id=$2::uuid AND r.company_id=$3::uuid
		`, campaignID, in.FromRecipientID, companyID).Scan(&oldEmail)
		if oldEmail != "" {
			if _, err := tx.Exec(ctx, `
				UPDATE sessions SET revoked_at=$3
				WHERE audience='recipient' AND campaign_ref=$1 AND revoked_at IS NULL
				  AND user_id IN (SELECT id FROM users WHERE email_normalized=$2)
			`, row.PublicRef, oldEmail, s.nowUTC()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET version=version+1, updated_by=$2::uuid WHERE id=$1::uuid`, campaignID, userID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, userID, companyID, "participation.swapped", "campaign", campaignID, requestID, map[string]any{
			"fromRecipientId": in.FromRecipientID, "toRecipientId": in.ToRecipientID, "entitlementPaise": amount, "reason": reason,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "participation.swapped", "campaign", campaignID+":"+fundedID, "A funded recipient was swapped at the same budget.", companyID)
	})
	if err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}
