package campaign

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

func (s *Service) Create(ctx context.Context, userID, companyID, requestID string, in CreateInput) (Campaign, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, true); err != nil {
		return Campaign{}, err
	}
	in.IdempotencyKey = cleanKey(in.IdempotencyKey)
	if in.IdempotencyKey != "" {
		if existing, ok, err := s.findIdempotent(ctx, companyID, in.IdempotencyKey); err != nil || ok {
			return existing, err
		}
	}
	var createdID string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		details, err := s.normalizeDetails(ctx, tx, companyID, in.DetailsInput, true)
		if err != nil {
			return err
		}
		brand, err := s.companyBrand(ctx, tx, companyID)
		if err != nil {
			return err
		}
		logoID := ""
		logoRevision := 0
		source := "company"
		if brand.logoID != "" {
			logoID = brand.logoID
			logoRevision = brand.revision
		}
		if brand.reusable() {
			details.Greeting = strings.TrimSpace(brand.greeting)
		} else if details.Greeting == "" {
			details.Greeting = strings.TrimSpace(brand.greeting)
		}
		ref, err := nextRef(ctx, tx, BusinessYear(s.now()))
		if err != nil {
			return err
		}
		step := details.CurrentStep
		if step == "" {
			step = "details"
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO campaigns (
			  company_id, public_ref, name, occasion_id, audience, audience_description, delivery_mode, office_id,
			  deadline_policy, explicit_deadline, branding_source, logo_file_id, logo_revision, greeting,
			  unclaimed_preference, current_step, status, created_by, updated_by, idempotency_key
			) VALUES (
			  $1::uuid, $2, $3, $4::uuid, $5, $6, $7, NULLIF($8, '')::uuid,
			  $9, NULLIF($10, '')::date, $11, NULLIF($12, '')::uuid, $13, $14,
			  $15, $16, 'draft', $17::uuid, $17::uuid, NULLIF($18, '')
			) RETURNING id::text
		`, companyID, ref, details.Name, details.OccasionID, details.Audience, details.AudienceDescription, details.DeliveryMode, details.OfficeID,
			details.DeadlinePolicy, details.ExplicitDeadline, source, logoID, logoRevision, details.Greeting,
			details.UnclaimedPreference, step, userID, in.IdempotencyKey).Scan(&createdID)
		if err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.create", createdID, requestID, map[string]any{"publicRef": ref})
	})
	if err != nil {
		if existing, ok, findErr := s.findIdempotent(ctx, companyID, in.IdempotencyKey); findErr != nil || ok {
			return existing, findErr
		}
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, createdID)
}

func (s *Service) UpdateDetails(ctx context.Context, userID, companyID, campaignID, requestID string, in DetailsInput) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, in.Version); err != nil {
			return err
		}
		details, err := s.normalizeDetails(ctx, tx, companyID, in, false)
		if err != nil {
			return err
		}
		if err := s.ensureStep(ctx, tx, companyID, campaignID, details.CurrentStep); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE campaigns SET
			  name = $3, occasion_id = $4::uuid, audience = $5, audience_description = $6,
			  delivery_mode = $7, office_id = NULLIF($8, '')::uuid, deadline_policy = $9,
			  explicit_deadline = NULLIF($10, '')::date,
			  unclaimed_preference = $11, current_step = $12
			WHERE id = $1::uuid AND company_id = $2::uuid
		`, campaignID, companyID, details.Name, details.OccasionID, details.Audience, details.AudienceDescription,
			details.DeliveryMode, details.OfficeID, details.DeadlinePolicy, details.ExplicitDeadline,
			details.UnclaimedPreference, details.CurrentStep)
		if err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.update", campaignID, requestID, map[string]any{"step": details.CurrentStep})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

type normalized struct {
	DetailsInput
	Greeting string
}

func (s *Service) normalizeDetails(ctx context.Context, q rowQuery, companyID string, in DetailsInput, creating bool) (normalized, error) {
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	in.Audience = strings.TrimSpace(in.Audience)
	in.AudienceDescription = strings.TrimSpace(in.AudienceDescription)
	in.DeliveryMode = strings.TrimSpace(in.DeliveryMode)
	in.DeadlinePolicy = strings.TrimSpace(in.DeadlinePolicy)
	in.UnclaimedPreference = strings.TrimSpace(in.UnclaimedPreference)
	in.CurrentStep = strings.TrimSpace(in.CurrentStep)
	if in.Audience == "" {
		in.Audience = "employees"
	}
	if in.DeliveryMode == "" {
		in.DeliveryMode = "individual"
	}
	if in.DeadlinePolicy == "" {
		in.DeadlinePolicy = "default_after_payment"
	}
	if in.UnclaimedPreference == "" {
		in.UnclaimedPreference = "voucher"
	}
	if in.CurrentStep == "" {
		in.CurrentStep = "details"
	}
	if !creating && !knownStep(in.CurrentStep) {
		fields["currentStep"] = "Choose a wizard step."
	}
	if in.CurrentStep == "payment" {
		fields["currentStep"] = "Payment is not part of this draft."
	}
	var occasionName, defaultName, occasionGreeting string
	var active bool
	if !uuidOK(in.OccasionID) {
		fields["occasionId"] = "Choose an active occasion."
	} else if err := q.QueryRow(ctx, `SELECT name, default_campaign_name, greeting, active FROM occasions WHERE id = $1::uuid`, in.OccasionID).Scan(&occasionName, &defaultName, &occasionGreeting, &active); err != nil || !active {
		fields["occasionId"] = "Choose an active occasion."
	}
	if in.Name == "" {
		in.Name = strings.TrimSpace(defaultName)
		if in.Name == "" {
			in.Name = strings.TrimSpace(occasionName)
		}
	}
	if in.Name == "" {
		fields["name"] = "Enter a campaign name."
	}
	switch in.Audience {
	case "employees", "customers":
		in.AudienceDescription = ""
	case "others":
		if in.AudienceDescription == "" {
			fields["audienceDescription"] = "Who are these gifts for? e.g. vendors, partners"
		}
	default:
		fields["audience"] = "Choose employees, customers or others."
	}
	switch in.DeliveryMode {
	case "individual":
		in.OfficeID = ""
	case "office":
		if strings.TrimSpace(in.OfficeID) == "" {
			fields["officeId"] = "Choose a saved office."
		} else if err := s.officeOK(ctx, q, companyID, in.OfficeID); err != nil {
			return normalized{}, err
		}
	default:
		fields["deliveryMode"] = "Choose how gifts are delivered."
	}
	switch in.DeadlinePolicy {
	case "default_after_payment":
		in.ExplicitDeadline = ""
	case "explicit":
		day, ok := ParseDate(in.ExplicitDeadline)
		if !ok {
			fields["explicitDeadline"] = "Enter a valid deadline."
		} else if DateBeforeToday(day, s.now()) {
			fields["explicitDeadline"] = "The deadline cannot be in the past."
		}
	default:
		fields["deadlinePolicy"] = "Choose a deadline."
	}
	if in.UnclaimedPreference != "voucher" && in.UnclaimedPreference != "refund" {
		fields["unclaimedPreference"] = "Choose what happens if a gift is unclaimed."
	}
	if err := invalid(fields); err != nil {
		return normalized{}, err
	}
	return normalized{DetailsInput: in, Greeting: strings.TrimSpace(occasionGreeting)}, nil
}

func knownStep(step string) bool {
	switch step {
	case "details", "branding", "recipients", "gifts", "billing", "payment":
		return true
	default:
		return false
	}
}

func (s *Service) officeOK(ctx context.Context, q rowQuery, companyID, officeID string) error {
	var pin string
	var active bool
	err := q.QueryRow(ctx, `SELECT pin, active FROM company_offices WHERE id = $1::uuid AND company_id = $2::uuid`, officeID, companyID).Scan(&pin, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"officeId": "Choose a saved office for this company."})
	}
	if err != nil {
		return err
	}
	if !active {
		return invalid(map[string]string{"officeId": "That office is no longer active."})
	}
	ok, err := s.areas.Allows(pin)
	if err != nil || !ok {
		return invalid(map[string]string{"officeId": "That office PIN is not currently serviceable."})
	}
	return nil
}

func (s *Service) ensureStep(ctx context.Context, q rowQuery, companyID, campaignID, step string) error {
	if step == "" || step == "details" || step == "branding" {
		return nil
	}
	item, err := s.load(ctx, q, companyID, campaignID)
	if err != nil {
		return err
	}
	if item.SkipBranding {
		return nil
	}
	if item.LogoFileID != "" && !item.PlacementApproved {
		return invalid(map[string]string{"branding": "Approve the logo placement before leaving branding."})
	}
	return nil
}

func (s *Service) UpdateBranding(ctx context.Context, userID, companyID, campaignID, requestID string, in BrandingInput) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		role, err := s.authorize(ctx, tx, userID, companyID, true)
		if err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, in.Version); err != nil {
			return err
		}
		greeting := strings.TrimSpace(in.Greeting)
		if len(greeting) > 500 {
			return invalid(map[string]string{"greeting": "Greeting is too long."})
		}
		if in.UseCompanyLogo {
			brand, err := s.companyBrand(ctx, tx, companyID)
			if err != nil {
				return err
			}
			if brand.logoID == "" {
				return invalid(map[string]string{"logo": "Save a company logo first."})
			}
			if _, err := tx.Exec(ctx, `
				UPDATE campaigns SET greeting = $3, branding_source = 'company', logo_file_id = $4::uuid, logo_revision = $5
				WHERE id = $1::uuid AND company_id = $2::uuid
			`, campaignID, companyID, greeting, brand.logoID, brand.revision); err != nil {
				return err
			}
			if err := s.supersedeMismatch(ctx, tx, campaignID, brand.logoID, brand.revision); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE campaigns SET greeting = $3 WHERE id = $1::uuid AND company_id = $2::uuid`, campaignID, companyID, greeting); err != nil {
			return err
		}
		if in.SaveGreetingAsDefault {
			if role != "owner" {
				return invalid(map[string]string{"greeting": "Only an owner can save the company greeting."})
			}
			if _, err := tx.Exec(ctx, `UPDATE companies SET greeting = $2 WHERE id = $1::uuid`, companyID, greeting); err != nil {
				return err
			}
		}
		if in.ApprovePlacement {
			if err := s.approve(ctx, tx, userID, companyID, campaignID); err != nil {
				return err
			}
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.update", campaignID, requestID, map[string]any{"branding": true})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) SaveLogo(ctx context.Context, userID, companyID, campaignID, requestID, declared string, body []byte, version int, saveCompany, approve bool, greeting string) (Campaign, error) {
	if len(body) == 0 || len(body) > s.maxByte {
		return Campaign{}, invalid(map[string]string{"logo": "Choose a logo image under the size limit."})
	}
	sniffed, ok := files.Sniff(body)
	if !ok {
		return Campaign{}, invalid(map[string]string{"logo": "Use a PNG, JPEG or WebP logo."})
	}
	if declared != "" && !strings.EqualFold(strings.TrimSpace(strings.Split(declared, ";")[0]), sniffed) {
		return Campaign{}, invalid(map[string]string{"logo": "The file contents do not match its type."})
	}
	key, err := randomKey()
	if err != nil {
		return Campaign{}, err
	}
	if s.files == nil {
		return Campaign{}, invalid(map[string]string{"logo": "File storage is unavailable."})
	}
	if err := s.files.Put(ctx, key, body); err != nil {
		return Campaign{}, err
	}
	err = s.tx(ctx, func(tx pgx.Tx) error {
		role, err := s.authorize(ctx, tx, userID, companyID, true)
		if err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, version); err != nil {
			return err
		}
		var fileID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO file_metadata (company_id, storage_key, content_type, byte_size, sha256, created_by)
			VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid) RETURNING id::text
		`, companyID, key, sniffed, len(body), shaHex(body), userID).Scan(&fileID); err != nil {
			return err
		}
		revision := 1
		source := "campaign"
		if saveCompany {
			if role != "owner" {
				return invalid(map[string]string{"logo": "Only an owner can save this as the company logo."})
			}
			if err := tx.QueryRow(ctx, `
				UPDATE companies SET logo_file_id = $2::uuid, logo_revision = logo_revision + 1, logo_placement_approved = false
				WHERE id = $1::uuid RETURNING logo_revision
			`, companyID, fileID).Scan(&revision); err != nil {
				return err
			}
			source = "company"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns SET logo_file_id = $3::uuid, logo_revision = $4, branding_source = $5, greeting = $6, force_branding = true
			WHERE id = $1::uuid AND company_id = $2::uuid
		`, campaignID, companyID, fileID, revision, source, strings.TrimSpace(greeting)); err != nil {
			return err
		}
		if err := s.supersedeMismatch(ctx, tx, campaignID, fileID, revision); err != nil {
			return err
		}
		if approve {
			if err := s.approve(ctx, tx, userID, companyID, campaignID); err != nil {
				return err
			}
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.update", campaignID, requestID, map[string]any{"logo": true})
	})
	if err != nil {
		_ = s.files.Delete(ctx, key)
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) Approve(ctx context.Context, userID, companyID, campaignID, requestID string, version int) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, version); err != nil {
			return err
		}
		if err := s.approve(ctx, tx, userID, companyID, campaignID); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.branding_approval", campaignID, requestID, map[string]any{"template": TemplateVersion})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) approve(ctx context.Context, tx pgx.Tx, userID, companyID, campaignID string) error {
	var logoID string
	var revision int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(logo_file_id::text, ''), logo_revision FROM campaigns WHERE id = $1::uuid AND company_id = $2::uuid
	`, campaignID, companyID).Scan(&logoID, &revision); err != nil {
		return err
	}
	if logoID == "" {
		return invalid(map[string]string{"approval": "Add a logo before approving placement."})
	}
	if _, err := tx.Exec(ctx, `
		UPDATE logo_placement_approvals SET superseded_at = now()
		WHERE campaign_id = $1::uuid AND superseded_at IS NULL
	`, campaignID); err != nil {
		return err
	}
	brand, err := s.companyBrand(ctx, tx, companyID)
	if err != nil {
		return err
	}
	reusable := logoID == brand.logoID && revision == brand.revision
	if _, err := tx.Exec(ctx, `
		INSERT INTO logo_placement_approvals (
		  campaign_id, company_id, approved_by, logo_file_id, logo_revision, template_version, reusable
		) VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, $7)
	`, campaignID, companyID, userID, logoID, revision, TemplateVersion, reusable); err != nil {
		return err
	}
	if reusable {
		if _, err := tx.Exec(ctx, `UPDATE companies SET logo_placement_approved = true WHERE id = $1::uuid`, companyID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET force_branding = false WHERE id = $1::uuid AND company_id = $2::uuid`, campaignID, companyID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) supersedeMismatch(ctx context.Context, tx pgx.Tx, campaignID, logoID string, revision int) error {
	_, err := tx.Exec(ctx, `
		UPDATE logo_placement_approvals SET superseded_at = now()
		WHERE campaign_id = $1::uuid AND superseded_at IS NULL
		  AND (logo_file_id <> $2::uuid OR logo_revision <> $3)
	`, campaignID, logoID, revision)
	return err
}

func (s *Service) EditBranding(ctx context.Context, userID, companyID, campaignID, requestID string, version int) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, version); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns SET force_branding = true, current_step = 'branding'
			WHERE id = $1::uuid AND company_id = $2::uuid
		`, campaignID, companyID); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.update", campaignID, requestID, map[string]any{"editBranding": true})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) ReplaceParticipants(ctx context.Context, userID, companyID, campaignID, requestID string, in ParticipantInput) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, in.Version); err != nil {
			return err
		}
		ids := uniqueIDs(in.RecipientIDs)
		if in.SelectAll {
			matched, err := s.matchRecipients(ctx, tx, companyID, in.Q, in.BudgetGroup, in.Department)
			if err != nil {
				return err
			}
			ids = uniqueIDs(append(ids, matched...))
		}
		remove := map[string]struct{}{}
		for _, id := range in.RemoveIDs {
			remove[id] = struct{}{}
		}
		filtered := make([]string, 0, len(ids))
		for _, id := range ids {
			if _, drop := remove[id]; !drop {
				filtered = append(filtered, id)
			}
		}
		if len(filtered) > 0 {
			var found int
			if err := tx.QueryRow(ctx, `
				SELECT count(*) FROM recipients
				WHERE company_id = $1::uuid AND active AND id = ANY($2::uuid[])
			`, companyID, filtered).Scan(&found); err != nil {
				return err
			}
			if found != len(filtered) {
				return invalid(map[string]string{"recipientIds": "Choose active recipients from this company only."})
			}
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM campaign_participants
			WHERE campaign_id = $1::uuid AND NOT (recipient_id = ANY(COALESCE($2::uuid[], '{}')))
		`, campaignID, filtered); err != nil {
			return err
		}
		if len(filtered) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO campaign_participants (campaign_id, company_id, recipient_id)
				SELECT $1::uuid, $2::uuid, r.id
				FROM recipients r
				WHERE r.company_id = $2::uuid AND r.id = ANY($3::uuid[])
				ON CONFLICT (campaign_id, recipient_id) WHERE lifecycle IN ('active', 'pending_funding') DO NOTHING
			`, campaignID, companyID, filtered); err != nil {
				return err
			}
		}
		if err := s.pruneExclusions(ctx, tx, companyID, campaignID); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.participants", campaignID, requestID, map[string]any{"count": len(filtered)})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) matchRecipients(ctx context.Context, q rowQuery, companyID, query, group, department string) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT id::text FROM recipients
		WHERE company_id = $1::uuid AND active
		  AND ($2 = '' OR name ILIKE '%' || $2 || '%' ESCAPE '\' OR email_normalized ILIKE '%' || $2 || '%' ESCAPE '\')
		  AND ($3 = '' OR budget_group_normalized = lower(btrim($3)))
		  AND ($4 = '' OR lower(department) = lower(btrim($4)))
	`, companyID, likeSafe(query), group, department)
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
	return ids, rows.Err()
}

func (s *Service) UpdateBudget(ctx context.Context, userID, companyID, campaignID, requestID string, in BudgetInput) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, in.Version); err != nil {
			return err
		}
		mode := strings.TrimSpace(in.Mode)
		if mode == "" {
			mode = "uniform"
		}
		if mode != "uniform" && mode != "group" {
			return invalid(map[string]string{"mode": "Choose a budget allocation."})
		}
		exclude := in.ExcludeImported
		if mode == "uniform" {
			in.Groups = nil
		}
		if in.DefaultBandID != "" {
			if err := s.activeBand(ctx, tx, in.DefaultBandID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `
			UPDATE campaigns SET budget_mode = $3, exclude_imported_defaults = $4, default_band_id = NULLIF($5, '')::uuid
			WHERE id = $1::uuid AND company_id = $2::uuid
		`, campaignID, companyID, mode, exclude, in.DefaultBandID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_group_budgets WHERE campaign_id = $1::uuid`, campaignID); err != nil {
			return err
		}
		for _, group := range in.Groups {
			name := strings.TrimSpace(group.BudgetGroup)
			if name == "" || group.BandID == "" {
				return invalid(map[string]string{"groups": "Each budget group needs an active band."})
			}
			if err := s.activeBand(ctx, tx, group.BandID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO campaign_group_budgets (campaign_id, company_id, budget_group, group_normalized, band_id)
				VALUES ($1::uuid, $2::uuid, $3, lower(btrim($3)), $4::uuid)
			`, campaignID, companyID, name, group.BandID); err != nil {
				if isUnique(err) {
					return invalid(map[string]string{"groups": "Each budget group can have one band."})
				}
				return err
			}
		}
		for _, id := range in.ClearOverrides {
			tag, err := tx.Exec(ctx, `
				UPDATE campaign_participants SET override_band_id = NULL
				WHERE campaign_id = $1::uuid AND company_id = $2::uuid AND recipient_id = $3::uuid
			`, campaignID, companyID, id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return invalid(map[string]string{"clearOverrides": "That recipient is not in this campaign."})
			}
		}
		for _, override := range in.Overrides {
			if err := s.activeBand(ctx, tx, override.BandID); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `
				UPDATE campaign_participants SET override_band_id = $4::uuid
				WHERE campaign_id = $1::uuid AND company_id = $2::uuid AND recipient_id = $3::uuid
			`, campaignID, companyID, override.RecipientID, override.BandID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return invalid(map[string]string{"overrides": "Overrides apply only to selected recipients in this company."})
			}
		}
		if err := s.pruneExclusions(ctx, tx, companyID, campaignID); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.budget", campaignID, requestID, map[string]any{
			"mode": mode, "excludeImported": exclude, "overrides": len(in.Overrides),
		})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) activeBand(ctx context.Context, q rowQuery, id string) error {
	var active bool
	err := q.QueryRow(ctx, `SELECT active FROM budget_bands WHERE id = $1::uuid`, id).Scan(&active)
	if err != nil || !active {
		return invalid(map[string]string{"bandId": "Choose an active budget band."})
	}
	return nil
}

func (s *Service) Gifts(ctx context.Context, userID, companyID, campaignID string) (GiftPool, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return GiftPool{}, err
	}
	if _, err := s.load(ctx, s.pool, companyID, campaignID); err != nil {
		return GiftPool{}, err
	}
	return s.giftPool(ctx, s.pool, companyID, campaignID)
}

func (s *Service) giftPool(ctx context.Context, q rowQuery, companyID, campaignID string) (GiftPool, error) {
	rows, err := s.resolvedRows(ctx, q, companyID, campaignID)
	if err != nil {
		return GiftPool{}, err
	}
	bandOrder := []string{}
	labels := map[string]string{}
	seen := map[string]struct{}{}
	for _, row := range rows {
		if !row.active || !row.resolved.OK {
			continue
		}
		if _, ok := seen[row.resolved.Band.ID]; ok {
			continue
		}
		seen[row.resolved.Band.ID] = struct{}{}
		bandOrder = append(bandOrder, row.resolved.Band.ID)
		labels[row.resolved.Band.ID] = row.resolved.Band.Label
	}
	pool := GiftPool{Bands: []GiftBand{}}
	if len(bandOrder) == 0 {
		return pool, nil
	}
	products, err := q.Query(ctx, `
		SELECT p.id::text, p.name, p.description, p.band_id::text, COALESCE(b.label, ''), COALESCE(p.campaign_price_paise, 0),
		  p.bundle_contents, COALESCE((SELECT array_agg(v.option_name || ': ' || v.option_value ORDER BY v.option_value) FROM product_variants v WHERE v.product_id = p.id), '{}'),
		  COALESCE((SELECT array_agg(i.id::text ORDER BY i.sort_order) FROM product_images i WHERE i.product_id = p.id), '{}'),
		  p.in_stock, p.active,
		  EXISTS (SELECT 1 FROM campaign_gift_exclusions e WHERE e.campaign_id = $1::uuid AND e.product_id = p.id)
		FROM products p
		LEFT JOIN budget_bands b ON b.id = p.band_id
		WHERE p.band_id = ANY($2::uuid[])
		ORDER BY p.name
	`, campaignID, bandOrder)
	if err != nil {
		return GiftPool{}, err
	}
	defer products.Close()
	grouped := map[string][]GiftView{}
	flat := map[string][]Gift{}
	for products.Next() {
		var view GiftView
		if err := products.Scan(&view.ID, &view.Name, &view.Description, &view.BandID, &view.BandLabel, &view.CampaignPricePaise, &view.Contents, &view.Variants, &view.ImageIDs, &view.InStock, &view.Active, &view.Excluded); err != nil {
			return GiftPool{}, err
		}
		view.Eligible = EligibleProduct(Gift{ID: view.ID, BandID: view.BandID, Active: view.Active, InStock: view.InStock, Excluded: view.Excluded})
		grouped[view.BandID] = append(grouped[view.BandID], view)
		flat[view.BandID] = append(flat[view.BandID], Gift{ID: view.ID, BandID: view.BandID, Active: view.Active, InStock: view.InStock, Excluded: view.Excluded, VariantN: len(view.Variants)})
	}
	if err := products.Err(); err != nil {
		return GiftPool{}, err
	}
	short := false
	for _, id := range bandOrder {
		views := grouped[id]
		if views == nil {
			views = []GiftView{}
		}
		count := EligibleCount(flat[id], id)
		meets := count >= 2
		if !meets {
			short = true
		}
		pool.Bands = append(pool.Bands, GiftBand{BandID: id, Label: labels[id], EligibleCount: count, MeetsMinimum: meets, Products: views})
	}
	if short {
		pool.Message = "Please keep at least two available gifts in each budget band so every recipient has a choice."
	}
	return pool, nil
}

func (s *Service) UpdatePool(ctx context.Context, userID, companyID, campaignID, requestID string, in PoolInput) (Campaign, error) {
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		if _, err := s.bump(ctx, tx, companyID, campaignID, userID, in.Version); err != nil {
			return err
		}
		preference := strings.TrimSpace(in.UnclaimedPreference)
		if preference == "" {
			preference = "voucher"
		}
		if preference != "voucher" && preference != "refund" {
			return invalid(map[string]string{"unclaimedPreference": "Choose what happens if a gift is unclaimed."})
		}
		ids := uniqueIDs(in.ExcludedProductIDs)
		pool, err := s.giftPool(ctx, tx, companyID, campaignID)
		if err != nil {
			return err
		}
		allowed := map[string]struct{}{}
		for _, band := range pool.Bands {
			for _, product := range band.Products {
				if product.Active && product.InStock && product.BandID == band.BandID {
					allowed[product.ID] = struct{}{}
				}
			}
		}
		for _, id := range ids {
			if _, ok := allowed[id]; !ok {
				return invalid(map[string]string{"excludedProductIds": "Gifts can only be removed from the exact assigned budget band."})
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM campaign_gift_exclusions WHERE campaign_id = $1::uuid`, campaignID); err != nil {
			return err
		}
		if len(ids) > 0 {
			if _, err := tx.Exec(ctx, `
				INSERT INTO campaign_gift_exclusions (campaign_id, company_id, product_id)
				SELECT $1::uuid, $2::uuid, p.id FROM products p WHERE p.id = ANY($3::uuid[])
			`, campaignID, companyID, ids); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE campaigns SET unclaimed_preference = $3 WHERE id = $1::uuid AND company_id = $2::uuid`, campaignID, companyID, preference); err != nil {
			return err
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.pool", campaignID, requestID, map[string]any{"excluded": len(ids)})
	})
	if err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) pruneExclusions(ctx context.Context, tx pgx.Tx, companyID, campaignID string) error {
	rows, err := s.resolvedRows(ctx, tx, companyID, campaignID)
	if err != nil {
		return err
	}
	bands := []string{}
	seen := map[string]struct{}{}
	for _, row := range rows {
		if row.active && row.resolved.OK {
			if _, ok := seen[row.resolved.Band.ID]; !ok {
				seen[row.resolved.Band.ID] = struct{}{}
				bands = append(bands, row.resolved.Band.ID)
			}
		}
	}
	if bands == nil {
		bands = []string{}
	}
	_, err = tx.Exec(ctx, `
		DELETE FROM campaign_gift_exclusions e
		USING products p
		WHERE e.campaign_id = $1::uuid AND e.product_id = p.id
		  AND NOT (p.band_id = ANY(COALESCE($2::uuid[], '{}')))
	`, campaignID, bands)
	return err
}

func (s *Service) Readiness(ctx context.Context, userID, companyID, campaignID string) (Readiness, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return Readiness{}, err
	}
	return s.draftReadiness(ctx, s.pool, companyID, campaignID)
}

func (s *Service) draftReadiness(ctx context.Context, q rowQuery, companyID, campaignID string) (Readiness, error) {
	item, err := s.load(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, err
	}
	issues := []Issue{}
	if item.Status != "draft" {
		issues = append(issues, Issue{Step: "details", Field: "status", Message: "This campaign can no longer be edited."})
	}
	if item.Audience == "others" && strings.TrimSpace(item.AudienceDescription) == "" {
		issues = append(issues, Issue{Step: "details", Field: "audienceDescription", Message: "Who are these gifts for? e.g. vendors, partners"})
	}
	if item.DeliveryMode == "office" {
		if err := s.officeOK(ctx, q, companyID, item.OfficeID); err != nil {
			issues = append(issues, Issue{Step: "details", Field: "officeId", Message: "Choose a saved office with a serviceable PIN."})
		}
	}
	if item.DeadlinePolicy == "explicit" {
		day, ok := ParseDate(item.ExplicitDeadline)
		if !ok || DateBeforeToday(day, s.now()) {
			issues = append(issues, Issue{Step: "details", Field: "explicitDeadline", Message: "Enter a deadline that is still ahead."})
		}
	}
	if !item.SkipBranding && item.LogoFileID != "" && !item.PlacementApproved {
		issues = append(issues, Issue{Step: "branding", Field: "approval", Message: "I approve this logo placement"})
	}
	rows, err := s.resolvedRows(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, err
	}
	active := 0
	missing := 0
	inactive := false
	for _, row := range rows {
		if !row.active {
			inactive = true
			continue
		}
		active++
		if !row.resolved.OK {
			missing++
		}
	}
	if inactive {
		issues = append(issues, Issue{Step: "recipients", Field: "recipient", Message: "Remove recipients who are no longer active."})
	}
	if active < 10 {
		issues = append(issues, Issue{Step: "recipients", Field: "count", Message: "Add at least 10 active recipients before billing."})
	}
	if missing > 0 {
		issues = append(issues, Issue{Step: "recipients", Field: "budget", Message: "Choose a budget for every selected recipient."})
	}
	pool, err := s.giftPool(ctx, q, companyID, campaignID)
	if err != nil {
		return Readiness{}, err
	}
	for _, band := range pool.Bands {
		if !band.MeetsMinimum {
			issues = append(issues, Issue{Step: "gifts", Field: band.Label, Message: "Please keep at least two available gifts in each budget band so every recipient has a choice."})
		}
	}
	if item.UnclaimedPreference != "voucher" && item.UnclaimedPreference != "refund" {
		issues = append(issues, Issue{Step: "gifts", Field: "unclaimedPreference", Message: "Choose what happens if a gift is unclaimed."})
	}
	ready := len(issues) == 0 && item.Status == "draft"
	message := "This draft is not ready for billing."
	if ready {
		message = "Ready for billing and review"
	}
	return Readiness{Ready: ready, Status: item.Status, Message: message, Issues: issues, Version: item.Version}, nil
}

func (s *Service) Duplicate(ctx context.Context, userID, companyID, campaignID, requestID string, in DuplicateInput) (DuplicateResult, error) {
	in.IdempotencyKey = cleanKey(in.IdempotencyKey)
	if in.IdempotencyKey != "" {
		if existing, ok, err := s.findIdempotent(ctx, companyID, in.IdempotencyKey); err != nil || ok {
			return DuplicateResult{Campaign: existing}, err
		}
	}
	var newID string
	var warnings []string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := s.authorize(ctx, tx, userID, companyID, true); err != nil {
			return err
		}
		var status, name, audience, description, delivery, office, policy, explicit, greeting, branding, logo, unclaimed, occasion string
		var revision, version int
		var exclude bool
		var mode, band string
		err := tx.QueryRow(ctx, `
			SELECT status, version, name, occasion_id::text, audience, audience_description, delivery_mode,
			  COALESCE(office_id::text, ''), deadline_policy, COALESCE(explicit_deadline::text, ''), greeting,
			  branding_source, COALESCE(logo_file_id::text, ''), logo_revision, unclaimed_preference,
			  exclude_imported_defaults, budget_mode, COALESCE(default_band_id::text, '')
			FROM campaigns WHERE id = $1::uuid AND company_id = $2::uuid
		`, campaignID, companyID).Scan(&status, &version, &name, &occasion, &audience, &description, &delivery, &office, &policy, &explicit, &greeting, &branding, &logo, &revision, &unclaimed, &exclude, &mode, &band)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		if version != in.Version {
			return errStale
		}
		if delivery == "office" {
			if err := s.officeOK(ctx, tx, companyID, office); err != nil {
				office = ""
				delivery = "individual"
				warnings = append(warnings, "The saved office is no longer serviceable, so the copy delivers to each person.")
			}
		}
		if policy == "explicit" {
			day, ok := ParseDate(explicit)
			if !ok || DateBeforeToday(day, s.now()) {
				policy = "default_after_payment"
				explicit = ""
				warnings = append(warnings, "The previous deadline has passed. The copy uses the standard seven days after payment.")
			}
		}
		ref, err := nextRef(ctx, tx, BusinessYear(s.now()))
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO campaigns (
			  company_id, public_ref, name, occasion_id, audience, audience_description, delivery_mode, office_id,
			  deadline_policy, explicit_deadline, branding_source, logo_file_id, logo_revision, greeting,
			  unclaimed_preference, current_step, exclude_imported_defaults, budget_mode, default_band_id,
			  status, created_by, updated_by, idempotency_key
			) VALUES (
			  $1::uuid, $2, $3, $4::uuid, $5, $6, $7, NULLIF($8,'')::uuid,
			  $9, NULLIF($10,'')::date, $11, NULLIF($12,'')::uuid, $13, $14,
			  $15, 'details', $16, $17, NULLIF($18,'')::uuid,
			  'draft', $19::uuid, $19::uuid, NULLIF($20,'')
			) RETURNING id::text
		`, companyID, ref, name, occasion, audience, description, delivery, office, policy, explicit, branding, logo, revision, greeting, unclaimed, exclude, mode, band, userID, in.IdempotencyKey).Scan(&newID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_group_budgets (campaign_id, company_id, budget_group, group_normalized, band_id)
			SELECT $2::uuid, company_id, budget_group, group_normalized, band_id
			FROM campaign_group_budgets WHERE campaign_id = $1::uuid
		`, campaignID, newID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO campaign_gift_exclusions (campaign_id, company_id, product_id)
			SELECT $2::uuid, e.company_id, e.product_id
			FROM campaign_gift_exclusions e
			JOIN products p ON p.id = e.product_id
			JOIN budget_bands b ON b.id = p.band_id
			WHERE e.campaign_id = $1::uuid AND p.active AND p.in_stock AND b.active
		`, campaignID, newID); err != nil {
			return err
		}
		if in.CopyRecipients {
			tag, err := tx.Exec(ctx, `
				INSERT INTO campaign_participants (campaign_id, company_id, recipient_id, override_band_id)
				SELECT $2::uuid, p.company_id, p.recipient_id, p.override_band_id
				FROM campaign_participants p
				JOIN recipients r ON r.id = p.recipient_id AND r.company_id = p.company_id
				WHERE p.campaign_id = $1::uuid AND r.active
			`, campaignID, newID)
			if err != nil {
				return err
			}
			var sourceCount int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM campaign_participants WHERE campaign_id = $1::uuid`, campaignID).Scan(&sourceCount); err != nil {
				return err
			}
			if int(tag.RowsAffected()) < sourceCount {
				warnings = append(warnings, "Recipients who are no longer active were left out of the copy.")
			}
		}
		return s.audit(ctx, tx, userID, companyID, "campaign.duplicate", newID, requestID, map[string]any{
			"source": campaignID, "copyRecipients": in.CopyRecipients,
		})
	})
	if err != nil {
		if existing, ok, findErr := s.findIdempotent(ctx, companyID, in.IdempotencyKey); findErr != nil || ok {
			return DuplicateResult{Campaign: existing}, findErr
		}
		return DuplicateResult{}, err
	}
	item, err := s.load(ctx, s.pool, companyID, newID)
	if err != nil {
		return DuplicateResult{}, err
	}
	if warnings == nil {
		warnings = []string{}
	}
	return DuplicateResult{Campaign: item, Warnings: warnings}, nil
}

func (s *Service) findIdempotent(ctx context.Context, companyID, key string) (Campaign, bool, error) {
	if key == "" {
		return Campaign{}, false, nil
	}
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id::text FROM campaigns WHERE company_id = $1::uuid AND idempotency_key = $2`, companyID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Campaign{}, false, nil
	}
	if err != nil {
		return Campaign{}, false, err
	}
	item, err := s.load(ctx, s.pool, companyID, id)
	return item, err == nil, err
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func cleanKey(value string) string {
	value = strings.TrimSpace(value)
	if len(value) < 8 || len(value) > 80 {
		return ""
	}
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return ""
		}
	}
	return value
}

func uniqueIDs(ids []string) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if !uuidOK(id) {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
