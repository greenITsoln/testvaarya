package participation

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

// CloseResult is one idempotent deadline closure.
type CloseResult struct {
	CampaignID           string `json:"campaignId"`
	Status               string `json:"status"`
	UnusedPrincipalPaise int64  `json:"unusedPrincipalPaise"`
	Participants         int    `json:"participants"`
	Repeated             bool   `json:"repeated"`
}

// CloseDue closes every live campaign whose selection deadline has passed.
func (s *Service) CloseDue(ctx context.Context) ([]CloseResult, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, company_id::text FROM campaigns
		WHERE status='live' AND selection_deadline IS NOT NULL AND selection_deadline <= $1
		ORDER BY selection_deadline, id
	`, s.nowUTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pair struct{ campaign, company string }
	var due []pair
	for rows.Next() {
		var item pair
		if err := rows.Scan(&item.campaign, &item.company); err != nil {
			return nil, err
		}
		due = append(due, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []CloseResult
	for _, item := range due {
		result, err := s.CloseCampaign(ctx, item.company, item.campaign)
		if err != nil {
			return nil, err
		}
		out = append(out, result)
	}
	return out, nil
}

// CloseByID closes one campaign after resolving its company. It does not scan other campaigns.
func (s *Service) CloseByID(ctx context.Context, campaignID string) (CloseResult, error) {
	var companyID string
	err := s.pool.QueryRow(ctx, `SELECT company_id::text FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return CloseResult{}, platform.ErrNotFound
	}
	if err != nil {
		return CloseResult{}, err
	}
	return s.CloseCampaign(ctx, companyID, campaignID)
}

// CloseCampaign marks unclaimed funded entitlements expired and records unused principal once.
func (s *Service) CloseCampaign(ctx context.Context, companyID, campaignID string) (CloseResult, error) {
	var result CloseResult
	err := s.tx(ctx, func(tx pgx.Tx) error {
		row, err := s.lockCampaign(ctx, tx, companyID, campaignID)
		if err != nil {
			return err
		}
		if row.Deadline == nil {
			return fail(http.StatusConflict, "conflict", "This campaign has no selection deadline.")
		}
		if row.Status == "selection_closed" {
			var amount int64
			var count int
			if err := tx.QueryRow(ctx, `
				SELECT gift_principal_paise, participant_count FROM unused_calculations
				WHERE campaign_id=$1::uuid AND cutoff_at=$2
			`, campaignID, *row.Deadline).Scan(&amount, &count); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			result = CloseResult{CampaignID: campaignID, Status: row.Status, UnusedPrincipalPaise: amount, Participants: count, Repeated: true}
			return nil
		}
		if row.Status != "live" || s.nowUTC().Before(*row.Deadline) {
			return fail(http.StatusConflict, "deadline_open", "The selection deadline has not passed.")
		}
		rows, err := tx.Query(ctx, `
			UPDATE funded_participations SET state='expired'
			WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND state='funded'
			RETURNING entitlement_paise
		`, campaignID, companyID)
		if err != nil {
			return err
		}
		var total int64
		var count int
		for rows.Next() {
			var amount int64
			if err := rows.Scan(&amount); err != nil {
				rows.Close()
				return err
			}
			total += amount
			count++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO unused_calculations (company_id, campaign_id, cutoff_at, gift_principal_paise, participant_count, preference)
			VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6)
			ON CONFLICT (campaign_id, cutoff_at) DO NOTHING
		`, companyID, campaignID, *row.Deadline, total, count, row.Preference); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET status='selection_closed', version=version+1 WHERE id=$1::uuid AND status='live'`, campaignID); err != nil {
			return err
		}
		if total > 0 {
			if err := s.exception(ctx, tx, companyID, campaignID, "unused_review", "Unused gift principal needs a manual voucher or refund. It is not a cash refund."); err != nil {
				return err
			}
		}
		if err := s.audit(ctx, tx, "", companyID, "campaign.closed", "campaign", campaignID, "deadline", map[string]any{
			"cutoff": row.Deadline.UTC().Format(time.RFC3339), "unusedPrincipalPaise": total, "participants": count,
		}); err != nil {
			return err
		}
		if err := s.alert(ctx, tx, "campaign.closed", "campaign", campaignID, "Selection closed. Unused gift principal was recorded.", companyID); err != nil {
			return err
		}
		if err := s.alert(ctx, tx, "unused.calculated", "campaign", campaignID, "Unused gift principal was calculated from funded unclaimed entitlements.", companyID); err != nil {
			return err
		}
		result = CloseResult{CampaignID: campaignID, Status: "selection_closed", UnusedPrincipalPaise: total, Participants: count}
		return nil
	})
	return result, err
}
