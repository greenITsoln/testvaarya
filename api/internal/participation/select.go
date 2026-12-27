package participation

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

// Eligibility is the Phase 14 gate for one participant. It does not choose a gift.
type Eligibility struct {
	Funded         bool `json:"funded"`
	Eligible       bool `json:"eligible"`
	Swapped        bool `json:"swapped"`
	CampaignLive   bool `json:"campaignLive"`
	DeadlinePassed bool `json:"deadlinePassed"`
	GiftConfirmed  bool `json:"giftConfirmed"`
	Settled        bool `json:"settled"`
	Reopened       bool `json:"reopened"`
}

// SelectionGate reports whether a participant can consume an entitlement.
func (s *Service) SelectionGate(ctx context.Context, companyID, campaignID, recipientID string) (Eligibility, error) {
	var out Eligibility
	var status, state, lifecycle string
	var deadline *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT c.status, c.selection_deadline, COALESCE(fp.state, ''), COALESCE(p.lifecycle, '')
		FROM campaigns c
		LEFT JOIN funded_participations fp ON fp.campaign_id = c.id AND fp.recipient_id = $3::uuid
		LEFT JOIN campaign_participants p ON p.campaign_id = c.id AND p.recipient_id = $3::uuid
		  AND p.lifecycle IN ('active', 'pending_funding', 'replaced')
		WHERE c.id = $1::uuid AND c.company_id = $2::uuid
		ORDER BY p.lifecycle NULLS LAST
		LIMIT 1
	`, campaignID, companyID, recipientID).Scan(&status, &deadline, &state, &lifecycle)
	if errors.Is(err, pgx.ErrNoRows) {
		return Eligibility{}, platform.ErrNotFound
	}
	if err != nil {
		return Eligibility{}, err
	}
	out.CampaignLive = status == "live"
	out.DeadlinePassed = deadline == nil || !deadline.After(s.nowUTC())
	out.Swapped = state == "superseded" || lifecycle == "replaced"
	out.GiftConfirmed = state == "selected"
	out.Settled = state == "settled"
	out.Funded = state == "funded" || state == "selected" || state == "expired" || state == "settled"
	var extensions int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM deadline_extensions WHERE campaign_id=$1::uuid`, campaignID).Scan(&extensions)
	out.Reopened = extensions > 0 && state == "funded"
	out.Eligible = out.CampaignLive && !out.DeadlinePassed && state == "funded" && lifecycle == "active"
	return out, nil
}

// CommitSelection locks one funded entitlement. It does not store a gift choice.
func (s *Service) CommitSelection(ctx context.Context, companyID, campaignID, recipientID string) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		row, err := s.lockCampaign(ctx, tx, companyID, campaignID)
		if err != nil {
			return err
		}
		if row.Status != "live" || row.Deadline == nil || !s.nowUTC().Before(*row.Deadline) {
			return fail(http.StatusConflict, "selection_closed", "This participant cannot choose a gift.")
		}
		var fundedID, state, lifecycle string
		err = tx.QueryRow(ctx, `
			SELECT fp.id::text, fp.state, p.lifecycle
			FROM funded_participations fp
			JOIN campaign_participants p ON p.campaign_id = fp.campaign_id AND p.recipient_id = fp.recipient_id AND p.lifecycle = 'active'
			WHERE fp.campaign_id=$1::uuid AND fp.company_id=$2::uuid AND fp.recipient_id=$3::uuid
			FOR UPDATE OF fp
		`, campaignID, companyID, recipientID).Scan(&fundedID, &state, &lifecycle)
		if errors.Is(err, pgx.ErrNoRows) || state != "funded" {
			return fail(http.StatusConflict, "selection_closed", "This participant cannot choose a gift.")
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE funded_participations SET state='selected' WHERE id=$1::uuid AND state='funded'`, fundedID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(http.StatusConflict, "selection_closed", "This entitlement was already used.")
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO gift_commitments (funded_participation_id, campaign_id, company_id, recipient_id, committed_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5)
		`, fundedID, campaignID, companyID, recipientID, s.nowUTC())
		return err
	})
}
