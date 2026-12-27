package participation

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/platform"
)

// DeadlineInput extends a selection deadline. The date is an Asia/Kolkata business day.
type DeadlineInput struct {
	Deadline string `json:"deadline"`
	Reason   string `json:"reason"`
	Confirm  bool   `json:"confirm"`
}

// CancelInput cancels a paid campaign without refunding it.
type CancelInput struct {
	Reason  string `json:"reason"`
	Confirm bool   `json:"confirm"`
}

// SettlementInput records a manual outcome. The amount is checked against unused principal.
type SettlementInput struct {
	Type              string `json:"type"`
	Status            string `json:"status"`
	AmountPaise       int64  `json:"amountPaise"`
	ExternalReference string `json:"externalReference"`
	Notes             string `json:"notes"`
	Confirm           bool   `json:"confirm"`
}

// ExtendDeadline records a later selection deadline and reopens only eligible expired people.
func (s *Service) ExtendDeadline(ctx context.Context, actor, campaignID, requestID string, in DeadlineInput) (View, error) {
	if !in.Confirm {
		return View{}, invalid(map[string]string{"confirm": "Confirm the new deadline."})
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return View{}, invalid(map[string]string{"reason": "Enter the reason for the extension."})
	}
	parsed, ok := campaign.ParseDate(in.Deadline)
	if !ok {
		return View{}, invalid(map[string]string{"deadline": "Enter the new selection day as YYYY-MM-DD."})
	}
	projected := campaign.Project(s.nowUTC(), &parsed, nil, false)
	revised, err := time.Parse(time.RFC3339, projected.DeadlineExclusive)
	if err != nil {
		return View{}, err
	}
	arrivalFrom, _ := time.Parse("2006-01-02", projected.ArrivalFrom)
	arrivalTo, _ := time.Parse("2006-01-02", projected.ArrivalTo)
	var companyID string
	err = s.tx(ctx, func(tx pgx.Tx) error {
		var status string
		var current *time.Time
		var previousFrom, previousTo *time.Time
		err := tx.QueryRow(ctx, `
			SELECT company_id::text, status, selection_deadline, arrival_from, arrival_to
			FROM campaigns WHERE id=$1::uuid FOR UPDATE
		`, campaignID).Scan(&companyID, &status, &current, &previousFrom, &previousTo)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "live" && status != "selection_closed" {
			return fail(http.StatusConflict, "conflict", "This campaign cannot have its deadline extended.")
		}
		if current == nil || !revised.After(*current) || !revised.After(s.nowUTC()) {
			return invalid(map[string]string{"deadline": "The new deadline must be later than the current deadline and still in the future."})
		}
		if err := s.reopen(ctx, tx, companyID, campaignID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns
			SET status='live', selection_deadline=$2, arrival_from=$3, arrival_to=$4, version=version+1
			WHERE id=$1::uuid
		`, campaignID, revised, arrivalFrom, arrivalTo); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO deadline_extensions (
			  company_id, campaign_id, previous_deadline, revised_deadline, previous_arrival_from, previous_arrival_to,
			  revised_arrival_from, revised_arrival_to, actor_user_id, reason
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9::uuid, $10)
		`, companyID, campaignID, *current, revised, previousFrom, previousTo, arrivalFrom, arrivalTo, actor, reason); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actor, companyID, "campaign.deadline_extended", "campaign", campaignID, requestID, map[string]any{
			"previousDeadline": current.UTC().Format(time.RFC3339), "revisedDeadline": revised.UTC().Format(time.RFC3339), "reason": reason,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "campaign.deadline_extended", "campaign", campaignID+":"+revised.UTC().Format(time.RFC3339), "The selection deadline was extended.", companyID)
	})
	if err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) reopen(ctx context.Context, tx pgx.Tx, companyID, campaignID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE funded_participations SET state='funded'
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND state='expired'
	`, campaignID, companyID)
	return err
}

// Cancel records an administrative cancellation and stops new selection and unpaid quotes.
func (s *Service) Cancel(ctx context.Context, actor, campaignID, requestID string, in CancelInput) (View, error) {
	if !in.Confirm {
		return View{}, invalid(map[string]string{"confirm": "Confirm the cancellation."})
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 || len(reason) > 500 {
		return View{}, invalid(map[string]string{"reason": "Enter the reason for cancellation."})
	}
	var companyID string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT company_id::text, status FROM campaigns WHERE id=$1::uuid FOR UPDATE`, campaignID).Scan(&companyID, &status)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if status != "live" && status != "selection_closed" {
			return fail(http.StatusConflict, "conflict", "Only a paid campaign can be cancelled here.")
		}
		var funded, selected, pending int
		var captured int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state IN ('funded','selected')`, campaignID).Scan(&funded); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state='selected'`, campaignID).Scan(&selected); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM campaign_participants WHERE campaign_id=$1::uuid AND lifecycle='pending_funding'`, campaignID).Scan(&pending); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount_paise), 0) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID).Scan(&captured); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE quotations SET lifecycle_status='cancelled', cancel_reason=$2, lifecycle_changed_at=$3
			WHERE campaign_id=$1::uuid AND lifecycle_status='issued'
		`, campaignID, reason, s.nowUTC()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL
			WHERE company_id=$1::uuid AND revoked_at IS NULL
			  AND quotation_id IN (SELECT id FROM quotations WHERE campaign_id=$3::uuid AND lifecycle_status='cancelled')
		`, companyID, s.nowUTC(), campaignID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE funding_batches SET status='cancelled' WHERE campaign_id=$1::uuid AND status='quoted'`, campaignID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaign_participants SET lifecycle='withdrawn'
			WHERE campaign_id=$1::uuid AND lifecycle='pending_funding'
		`, campaignID); err != nil {
			return err
		}
		var pendingOps int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM payment_operations
			WHERE campaign_id=$1::uuid AND status IN ('reserving','pending','uncertain')
		`, campaignID).Scan(&pendingOps); err != nil {
			return err
		}
		if pendingOps > 0 {
			if _, err := tx.Exec(ctx, `
				UPDATE payment_operations SET status='review', updated_at=$2
				WHERE campaign_id=$1::uuid AND status IN ('reserving','pending','uncertain')
			`, campaignID, s.nowUTC()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO payment_exceptions (company_id, campaign_id, provider, reason, notes)
				SELECT $1::uuid, $2::uuid, provider, 'pending_capture_on_cancel', 'A payment was still open when the campaign was cancelled.'
				FROM payment_operations WHERE campaign_id=$2::uuid AND status='review'
				LIMIT 1
			`, companyID, campaignID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_cancellations (campaign_id, company_id, actor_user_id, reason, funded_count, selected_count, pending_count, captured_paise)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8)
		`, campaignID, companyID, actor, reason, funded, selected, pending, captured); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET status='cancelled', version=version+1 WHERE id=$1::uuid`, campaignID); err != nil {
			return err
		}
		if err := s.exception(ctx, tx, companyID, campaignID, "cancellation_follow_up", "Cancellation does not refund captured funds or cancel committed fulfilment."); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actor, companyID, "campaign.cancelled", "campaign", campaignID, requestID, map[string]any{
			"reason": reason, "funded": funded, "selected": selected, "pending": pending, "capturedPaise": captured,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "campaign.cancelled", "campaign", campaignID, "A paid campaign was cancelled. Captured funds were not refunded.", companyID)
	})
	if err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

// RecordSettlement stores a manual voucher or refund outcome for the preserved preference.
func (s *Service) RecordSettlement(ctx context.Context, actor, campaignID, requestID string, in SettlementInput) (Unused, error) {
	if !in.Confirm {
		return Unused{}, invalid(map[string]string{"confirm": "Confirm the manual settlement."})
	}
	status := in.Status
	if status != "pending_review" && status != "pending_action" && status != "completed" {
		return Unused{}, invalid(map[string]string{"status": "Choose pending review, pending action, or completed."})
	}
	var companyID, preference string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var campaignStatus string
		err := tx.QueryRow(ctx, `SELECT company_id::text, unclaimed_preference, status FROM campaigns WHERE id=$1::uuid FOR UPDATE`, campaignID).Scan(&companyID, &preference, &campaignStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if campaignStatus != "selection_closed" && campaignStatus != "cancelled" {
			return fail(http.StatusConflict, "conflict", "Unused amounts can be settled after the selection deadline.")
		}
		if in.Type != preference {
			return fail(http.StatusUnprocessableEntity, "preference_mismatch", "The settlement type must match the campaign preference.")
		}
		var existing int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM manual_settlements WHERE campaign_id=$1::uuid`, campaignID).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return fail(http.StatusConflict, "duplicate_settlement", "A settlement is already recorded for this campaign.")
		}
		policy, err := s.financePolicy(ctx, tx)
		if err != nil {
			return err
		}
		if status == "completed" && !policy.ok {
			return fail(http.StatusUnprocessableEntity, "pricing_configuration_required", "A financial policy is required before a monetary settlement can be completed.")
		}
		if status != "pending_review" && !policy.ok {
			return fail(http.StatusUnprocessableEntity, "pricing_configuration_required", "A financial policy is required before this monetary outcome can be recorded.")
		}
		var outstanding int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(entitlement_paise), 0) FROM funded_participations WHERE campaign_id=$1::uuid AND state='expired'`, campaignID).Scan(&outstanding); err != nil {
			return err
		}
		if in.AmountPaise < 0 || in.AmountPaise > outstanding {
			return fail(http.StatusUnprocessableEntity, "amount_above_balance", "The settlement cannot exceed the outstanding unused principal.")
		}
		if status == "completed" {
			if strings.TrimSpace(in.ExternalReference) == "" {
				return invalid(map[string]string{"externalReference": "Enter the external voucher or refund reference."})
			}
			rows, err := tx.Query(ctx, `
				SELECT id::text, entitlement_paise FROM funded_participations
				WHERE campaign_id=$1::uuid AND state='expired' ORDER BY recipient_id FOR UPDATE
			`, campaignID)
			if err != nil {
				return err
			}
			var expired []entitlement
			for rows.Next() {
				var item entitlement
				if err := rows.Scan(&item.ID, &item.Amount); err != nil {
					rows.Close()
					return err
				}
				expired = append(expired, item)
			}
			rows.Close()
			covered, ok := cover(expired, in.AmountPaise)
			if !ok {
				return fail(http.StatusUnprocessableEntity, "settlement_boundary", "The amount must match whole unclaimed entitlements.")
			}
			for _, id := range covered {
				if _, err := tx.Exec(ctx, `UPDATE funded_participations SET state='settled' WHERE id=$1::uuid AND state='expired'`, id); err != nil {
					return err
				}
			}
		}
		completed := any(nil)
		if status == "completed" {
			completed = s.nowUTC()
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO manual_settlements (
			  company_id, campaign_id, settlement_type, status, amount_paise, external_reference, notes,
			  policy_profile, policy_version, actor_user_id, completed_at
			) VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10::uuid, $11)
		`, companyID, campaignID, in.Type, status, in.AmountPaise, strings.TrimSpace(in.ExternalReference), strings.TrimSpace(in.Notes), policy.profile, policy.version, actor, completed)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return fail(http.StatusConflict, "duplicate_settlement", "A settlement is already recorded for this campaign.")
		}
		if err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actor, companyID, "settlement.recorded", "campaign", campaignID, requestID, map[string]any{
			"type": in.Type, "status": status, "amountPaise": in.AmountPaise, "policy": policy.profile,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "settlement.recorded", "campaign", campaignID, "A manual settlement was recorded. No automatic refund or voucher was issued.", companyID)
	})
	if err != nil {
		return Unused{}, err
	}
	row, err := s.lockCampaign(ctx, s.pool, companyID, campaignID)
	if err != nil {
		return Unused{}, err
	}
	return s.unused(ctx, s.pool, companyID, campaignID, row.Preference)
}

// AdminUnused returns the unused breakdown for an administrator.
func (s *Service) AdminUnused(ctx context.Context, campaignID string) (Unused, error) {
	var companyID, preference string
	err := s.pool.QueryRow(ctx, `SELECT company_id::text, unclaimed_preference FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&companyID, &preference)
	if errors.Is(err, pgx.ErrNoRows) {
		return Unused{}, platform.ErrNotFound
	}
	if err != nil {
		return Unused{}, err
	}
	return s.unused(ctx, s.pool, companyID, campaignID, preference)
}
