package participation

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/auth"
)

// ConfirmContact marks a corrected campaign email verified after that mailbox proves the code.
func (s *Service) ConfirmContact(ctx context.Context, email string) error {
	email = normalizeEmail(email)
	_, err := s.pool.Exec(ctx, `
		UPDATE campaign_contacts SET email_verified_at=$2, updated_at=$2
		WHERE email=$1 AND email_verified_at IS NULL
	`, email, s.nowUTC())
	return err
}

// Lookup resolves recipient access from funded participation and campaign contacts.
func (s *Service) Lookup(ctx context.Context, email string) (auth.RecipientAccess, error) {
	email = normalizeEmail(email)
	var ref, status, state string
	var deadline time.Time
	var verified bool
	err := s.pool.QueryRow(ctx, `
		SELECT c.public_ref, c.selection_deadline, c.status, fp.state,
		  (cc.recipient_id IS NULL OR cc.email_verified_at IS NOT NULL)
		FROM funded_participations fp
		JOIN campaigns c ON c.id = fp.campaign_id AND c.company_id = fp.company_id
		JOIN recipients r ON r.id = fp.recipient_id AND r.company_id = fp.company_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = c.id AND cc.recipient_id = r.id
		WHERE fp.state IN ('funded', 'selected', 'expired', 'settled')
		  AND c.status IN ('live', 'selection_closed')
		  AND lower(COALESCE(cc.email, r.email_normalized)) = $1
		ORDER BY (c.status = 'live' AND fp.state = 'funded') DESC, c.activated_at DESC NULLS LAST
		LIMIT 1
	`, email).Scan(&ref, &deadline, &status, &state, &verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return auth.RecipientAccess{}, nil
	}
	if err != nil {
		return auth.RecipientAccess{}, err
	}
	if !verified {
		return auth.RecipientAccess{}, nil
	}
	open := status == "live" && state == "funded" && deadline.After(s.nowUTC())
	return auth.RecipientAccess{Eligible: true, CampaignRef: ref, Deadline: deadline, SelectionOpen: open}, nil
}
