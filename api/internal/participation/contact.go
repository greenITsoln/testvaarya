package participation

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/platform"
)

// ContactInput corrects the campaign contact. It does not change the funded budget.
type ContactInput struct {
	Version     int    `json:"version"`
	RecipientID string `json:"recipientId"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
}

// CorrectContact updates one campaign contact and revokes the previous campaign login.
func (s *Service) CorrectContact(ctx context.Context, userID, companyID, campaignID, requestID, rawCookie string, in ContactInput) (View, error) {
	email := normalizeEmail(in.Email)
	phone := strings.TrimSpace(in.Phone)
	fields := map[string]string{}
	if !emailOK(email) {
		fields["email"] = "Enter a valid email address."
	}
	if !phoneOK(phone) {
		fields["phone"] = "Enter a valid phone number."
	}
	if len(fields) > 0 {
		return View{}, invalid(fields)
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
		if row.Status != "live" && row.Status != "selection_closed" {
			return fail(http.StatusConflict, "conflict", "Contact corrections are available after payment.")
		}
		if row.Version != in.Version {
			return fail(http.StatusConflict, "conflict", "This campaign changed in another session. Refresh and try again.")
		}
		var masterEmail, masterPhone string
		err = tx.QueryRow(ctx, `
			SELECT r.email_normalized, r.phone
			FROM campaign_participants p
			JOIN recipients r ON r.id = p.recipient_id AND r.company_id = p.company_id
			WHERE p.campaign_id=$1::uuid AND p.company_id=$2::uuid AND p.recipient_id=$3::uuid AND p.lifecycle='active'
			FOR UPDATE OF p
		`, campaignID, companyID, in.RecipientID).Scan(&masterEmail, &masterPhone)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrNotFound
			}
			return err
		}
		var currentEmail, currentPhone string
		err = tx.QueryRow(ctx, `SELECT email, phone FROM campaign_contacts WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid FOR UPDATE`, campaignID, in.RecipientID).Scan(&currentEmail, &currentPhone)
		if errors.Is(err, pgx.ErrNoRows) {
			currentEmail, currentPhone = masterEmail, masterPhone
		} else if err != nil {
			return err
		}
		if currentEmail == email && currentPhone == phone {
			return nil
		}
		if err := s.emailAvailable(ctx, tx, companyID, campaignID, in.RecipientID, email); err != nil {
			return err
		}
		if email == currentEmail {
			if _, err := tx.Exec(ctx, `
				INSERT INTO campaign_contacts (campaign_id, company_id, recipient_id, email, phone, email_verified_at)
				VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6)
				ON CONFLICT (campaign_id, recipient_id) DO UPDATE
				SET phone=EXCLUDED.phone, updated_at=now()
			`, campaignID, companyID, in.RecipientID, email, phone, s.nowUTC()); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_contacts (campaign_id, company_id, recipient_id, email, phone, email_verified_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, NULL)
			ON CONFLICT (campaign_id, recipient_id) DO UPDATE
			SET email=EXCLUDED.email, phone=EXCLUDED.phone, email_verified_at=NULL, updated_at=now()
		`, campaignID, companyID, in.RecipientID, email, phone); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO contact_corrections (company_id, campaign_id, recipient_id, previous_email, new_email, previous_phone, new_phone, actor_user_id)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, $6, $7, $8::uuid)
		`, companyID, campaignID, in.RecipientID, currentEmail, email, currentPhone, phone, userID); err != nil {
			return err
		}
		if email != currentEmail {
			if _, err := tx.Exec(ctx, `
				UPDATE sessions SET revoked_at=$3
				WHERE audience='recipient' AND campaign_ref=$1 AND revoked_at IS NULL
				  AND user_id IN (SELECT id FROM users WHERE email_normalized=$2)
			`, row.PublicRef, currentEmail, s.nowUTC()); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE otp_challenges SET superseded_at=$2
				WHERE email_normalized=$1 AND purpose='recipient_login' AND consumed_at IS NULL AND superseded_at IS NULL
			`, currentEmail, s.nowUTC()); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET version=version+1, updated_by=$2::uuid WHERE id=$1::uuid`, campaignID, userID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, userID, companyID, "participation.contact_corrected", "campaign", campaignID, requestID, map[string]any{
			"recipientId": in.RecipientID, "emailChanged": email != currentEmail, "phoneChanged": phone != currentPhone,
		}); err != nil {
			return err
		}
		return s.alert(ctx, tx, "participation.corrected", "campaign", campaignID+":"+in.RecipientID, "A campaign contact was corrected.", companyID)
	})
	if err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) emailAvailable(ctx context.Context, tx pgx.Tx, companyID, campaignID, recipientID, email string) error {
	var otherCompany bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recipients WHERE email_normalized=$1 AND company_id <> $2::uuid)`, email, companyID).Scan(&otherCompany); err != nil {
		return err
	}
	if otherCompany {
		return invalid(map[string]string{"email": "This email belongs to another company and cannot be changed here."})
	}
	var otherPerson bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM recipients WHERE company_id=$1::uuid AND email_normalized=$2 AND id <> $3::uuid)`, companyID, email, recipientID).Scan(&otherPerson); err != nil {
		return err
	}
	if otherPerson {
		return invalid(map[string]string{"email": "Another recipient in this company already uses this email."})
	}
	var clash bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1
		  FROM campaign_participants p
		  JOIN recipients r ON r.id = p.recipient_id AND r.company_id = p.company_id
		  LEFT JOIN campaign_contacts cc ON cc.campaign_id = p.campaign_id AND cc.recipient_id = p.recipient_id
		  WHERE p.campaign_id=$1::uuid AND p.lifecycle IN ('active', 'pending_funding') AND p.recipient_id <> $2::uuid
		    AND lower(COALESCE(cc.email, r.email_normalized)) = $3
		)
	`, campaignID, recipientID, email).Scan(&clash)
	if err != nil {
		return err
	}
	if clash {
		return invalid(map[string]string{"email": "Another person in this campaign already uses this email."})
	}
	return nil
}
