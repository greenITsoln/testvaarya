package campaign

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/area"
	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

const timeGuidance = "About 10 minutes. This is guidance, not a guarantee."

// Service stores company campaign drafts.
type Service struct {
	pool    *pgxpool.Pool
	areas   area.Policy
	files   files.Store
	now     func() time.Time
	maxByte int
}

func New(pool *pgxpool.Pool, areas area.Policy, blobs files.Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	if areas == nil {
		areas = area.Unconfigured{}
	}
	return &Service{pool: pool, areas: areas, files: blobs, now: now, maxByte: 2_000_000}
}

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) authorize(ctx context.Context, q rowQuery, userID, companyID string, write bool) (string, error) {
	var role, status string
	err := q.QueryRow(ctx, `
		SELECT role, status FROM memberships WHERE company_id = $1::uuid AND user_id = $2::uuid
	`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return "", platform.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	switch role {
	case "owner", "hr_manager":
		return role, nil
	case "viewer":
		if write {
			return "", platform.ErrForbidden
		}
		return role, nil
	default:
		return "", platform.ErrForbidden
	}
}

func (s *Service) bump(ctx context.Context, tx pgx.Tx, companyID, campaignID, actor string, version int) (int, error) {
	var next int
	err := tx.QueryRow(ctx, `
		UPDATE campaigns
		SET version = version + 1, updated_by = $4::uuid
		WHERE id = $1::uuid AND company_id = $2::uuid AND version = $3 AND status = 'draft'
		RETURNING version
	`, campaignID, companyID, version, actor).Scan(&next)
	if err == nil {
		return next, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM campaigns WHERE id = $1::uuid AND company_id = $2::uuid`, campaignID, companyID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, platform.ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	if status != "draft" {
		return 0, errLocked
	}
	return 0, errStale
}

func (s *Service) audit(ctx context.Context, tx pgx.Tx, actor, companyID, action, entity, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "campaign"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES ($1::uuid, $2::uuid, $3, 'campaign', $4, $5, $6::jsonb)
	`, actor, companyID, action, entity, requestID, raw)
	return err
}

func (s *Service) Options(ctx context.Context, userID, companyID string) (Options, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return Options{}, err
	}
	options := Options{}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, name, default_campaign_name, greeting, COALESCE(cutoff_on::text, '')
		FROM occasions WHERE active ORDER BY name
	`)
	if err != nil {
		return Options{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var item OccasionOption
		if err := rows.Scan(&item.ID, &item.Name, &item.DefaultCampaignName, &item.Greeting, &item.CutoffOn); err != nil {
			return Options{}, err
		}
		options.Occasions = append(options.Occasions, item)
	}
	if err := rows.Err(); err != nil {
		return Options{}, err
	}
	bands, err := s.pool.Query(ctx, `SELECT id::text, label, amount_paise FROM budget_bands WHERE active ORDER BY amount_paise`)
	if err != nil {
		return Options{}, err
	}
	defer bands.Close()
	for bands.Next() {
		var item BandOption
		if err := bands.Scan(&item.ID, &item.Label, &item.AmountPaise); err != nil {
			return Options{}, err
		}
		options.Bands = append(options.Bands, item)
	}
	if err := bands.Err(); err != nil {
		return Options{}, err
	}
	offices, err := s.pool.Query(ctx, `
		SELECT id::text, label, pin FROM company_offices
		WHERE company_id = $1::uuid AND active ORDER BY label
	`, companyID)
	if err != nil {
		return Options{}, err
	}
	defer offices.Close()
	for offices.Next() {
		var item OfficeOption
		if err := offices.Scan(&item.ID, &item.Label, &item.PIN); err != nil {
			return Options{}, err
		}
		options.Offices = append(options.Offices, item)
	}
	if options.Occasions == nil {
		options.Occasions = []OccasionOption{}
	}
	if options.Bands == nil {
		options.Bands = []BandOption{}
	}
	if options.Offices == nil {
		options.Offices = []OfficeOption{}
	}
	brand, err := s.companyBrand(ctx, s.pool, companyID)
	if err != nil {
		return Options{}, err
	}
	options.SkipBranding = brand.reusable()
	return options, offices.Err()
}

func (s *Service) List(ctx context.Context, userID, companyID string, query ListQuery) (Page, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return Page{}, err
	}
	if query.Page < 1 {
		query.Page = 1
	}
	if query.PageSize < 1 || query.PageSize > 50 {
		query.PageSize = 20
	}
	start, ok := PeriodStart(s.now(), query.Period)
	if !ok {
		return Page{}, invalid(map[string]string{"period": "Choose a date period."})
	}
	if query.Status != "" && !knownStatus(query.Status) {
		return Page{}, invalid(map[string]string{"status": "Choose a campaign status."})
	}
	if query.Occasion != "" && !uuidOK(query.Occasion) {
		return Page{}, invalid(map[string]string{"occasionId": "Choose an occasion."})
	}
	var occasion *string
	if query.Occasion != "" {
		occasion = &query.Occasion
	}
	where := `
		FROM campaigns c
		WHERE c.company_id = $1::uuid
		  AND ($2 = '' OR c.name ILIKE '%' || $2 || '%' ESCAPE '\' OR c.public_ref ILIKE '%' || $2 || '%' ESCAPE '\')
		  AND ($3 = '' OR c.status = $3)
		  AND ($4::uuid IS NULL OR c.occasion_id = $4::uuid)
		  AND ($5::timestamptz IS NULL OR c.created_at >= $5)
	`
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) `+where, companyID, likeSafe(query.Q), query.Status, occasion, start).Scan(&total); err != nil {
		return Page{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id::text `+where+` ORDER BY c.updated_at DESC, c.public_ref DESC LIMIT $6 OFFSET $7`,
		companyID, likeSafe(query.Q), query.Status, occasion, start, query.PageSize, (query.Page-1)*query.PageSize)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{Page: query.Page, PageSize: query.PageSize, Total: total, Items: []Campaign{}}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return Page{}, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	for _, id := range ids {
		item, err := s.Get(ctx, userID, companyID, id)
		if err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

func (s *Service) Get(ctx context.Context, userID, companyID, campaignID string) (Campaign, error) {
	if _, err := s.authorize(ctx, s.pool, userID, companyID, false); err != nil {
		return Campaign{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) load(ctx context.Context, q rowQuery, companyID, campaignID string) (Campaign, error) {
	var item Campaign
	var explicit, officeID, logoID, cutoff string
	var created, updated time.Time
	var force bool
	err := q.QueryRow(ctx, `
		SELECT c.id::text, c.public_ref, c.company_id::text, c.name, c.occasion_id::text, o.name,
		  o.greeting, c.audience, c.audience_description, c.delivery_mode, COALESCE(c.office_id::text, ''),
		  c.deadline_policy, COALESCE(c.explicit_deadline::text, ''), COALESCE(o.cutoff_on::text, ''),
		  c.greeting, c.branding_source, COALESCE(c.logo_file_id::text, ''), c.logo_revision,
		  c.unclaimed_preference, c.current_step, c.force_branding, c.status, c.version,
		  c.created_at, c.updated_at
		FROM campaigns c
		JOIN occasions o ON o.id = c.occasion_id
		WHERE c.id = $1::uuid AND c.company_id = $2::uuid
	`, campaignID, companyID).Scan(
		&item.ID, &item.PublicRef, &item.CompanyID, &item.Name, &item.OccasionID, &item.OccasionName,
		&item.SuggestedGreeting, &item.Audience, &item.AudienceDescription, &item.DeliveryMode, &officeID,
		&item.DeadlinePolicy, &explicit, &cutoff, &item.Greeting, &item.BrandingSource, &logoID, &item.LogoRevision,
		&item.UnclaimedPreference, &item.CurrentStep, &force, &item.Status, &item.Version, &created, &updated,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Campaign{}, platform.ErrNotFound
	}
	if err != nil {
		return Campaign{}, err
	}
	item.OfficeID = officeID
	item.ExplicitDeadline = explicit
	item.LogoFileID = logoID
	item.CreatedAt = created.UTC().Format(time.RFC3339)
	item.UpdatedAt = updated.UTC().Format(time.RFC3339)
	item.SavedLabel = "Last saved " + updated.In(platform.BusinessLocation).Format("2 Jan 2006, 15:04") + " IST"
	item.TimeGuidance = timeGuidance
	item.UnclaimedLabel = UnclaimedLabel
	item.UnclaimedExplanation = unclaimedText(item.UnclaimedPreference)
	var cutoffAt *time.Time
	if cutoff != "" {
		parsed, _ := ParseDate(cutoff)
		cutoffAt = &parsed
	}
	var explicitAt *time.Time
	estimate := item.DeadlinePolicy != "explicit"
	if item.ExplicitDeadline != "" {
		parsed, _ := ParseDate(item.ExplicitDeadline)
		explicitAt = &parsed
		estimate = false
	}
	base := s.now()
	if explicitAt != nil {
		item.Projection = Project(base, explicitAt, cutoffAt, false)
	} else {
		item.Projection = Project(base, nil, cutoffAt, estimate)
	}
	summary, err := s.summarize(ctx, q, companyID, campaignID)
	if err != nil {
		return Campaign{}, err
	}
	item.ParticipantCount = summary.RecipientCount
	item.GiftSubtotalPaise = summary.GiftSubtotalPaise
	brand, err := s.companyBrand(ctx, q, companyID)
	if err != nil {
		return Campaign{}, err
	}
	approved, err := s.placementCurrent(ctx, q, companyID, campaignID, logoID, item.LogoRevision, brand)
	if err != nil {
		return Campaign{}, err
	}
	item.PlacementApproved = approved || logoID == ""
	item.SkipBranding = !force && logoID != "" && logoID == brand.logoID && item.LogoRevision == brand.revision && strings.TrimSpace(item.Greeting) == strings.TrimSpace(brand.greeting) && brand.reusable()
	item.Steps = buildSteps(item.SkipBranding, item.Status)
	item.StepCount = len(item.Steps)
	return item, nil
}

func unclaimedText(preference string) string {
	if preference == "refund" {
		return "The unused amount is returned manually. This draft does not start a refund."
	}
	return "Unclaimed gifts become a dining card or voucher. Purchasing and sending vouchers is not part of this draft."
}

func buildSteps(skip bool, status string) []Step {
	labels := []struct{ id, label string }{
		{"details", "Details"},
		{"branding", "Branding"},
		{"recipients", "Recipients"},
		{"gifts", "Gifts"},
		{"billing", "Billing"},
		{"payment", "Payment"},
	}
	steps := make([]Step, 0, len(labels))
	index := 1
	for _, item := range labels {
		if skip && item.id == "branding" {
			continue
		}
		enabled := item.id != "payment" || status == "awaiting_payment" || status == "live"
		steps = append(steps, Step{ID: item.id, Label: item.label, Index: index, Enabled: enabled})
		index++
	}
	return steps
}

type companyBrand struct {
	logoID   string
	revision int
	greeting string
	flag     bool
	row      bool
}

func (b companyBrand) reusable() bool {
	return b.logoID != "" && strings.TrimSpace(b.greeting) != "" && (b.flag || b.row) && b.row
}

func (s *Service) companyBrand(ctx context.Context, q rowQuery, companyID string) (companyBrand, error) {
	var brand companyBrand
	err := q.QueryRow(ctx, `
		SELECT COALESCE(logo_file_id::text, ''), logo_revision, greeting, logo_placement_approved
		FROM companies WHERE id = $1::uuid
	`, companyID).Scan(&brand.logoID, &brand.revision, &brand.greeting, &brand.flag)
	if errors.Is(err, pgx.ErrNoRows) {
		return companyBrand{}, platform.ErrNotFound
	}
	if err != nil || brand.logoID == "" {
		return brand, err
	}
	err = q.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM logo_placement_approvals
		  WHERE company_id = $1::uuid AND logo_file_id = $2::uuid AND logo_revision = $3
		    AND template_version = $4 AND reusable AND superseded_at IS NULL
		)
	`, companyID, brand.logoID, brand.revision, TemplateVersion).Scan(&brand.row)
	return brand, err
}

func (s *Service) placementCurrent(ctx context.Context, q rowQuery, companyID, campaignID, logoID string, revision int, brand companyBrand) (bool, error) {
	if logoID == "" {
		return false, nil
	}
	var current bool
	err := q.QueryRow(ctx, `
		SELECT EXISTS (
		  SELECT 1 FROM logo_placement_approvals
		  WHERE campaign_id = $1::uuid AND logo_file_id = $2::uuid AND logo_revision = $3
		    AND template_version = $4 AND superseded_at IS NULL
		)
	`, campaignID, logoID, revision, TemplateVersion).Scan(&current)
	if err != nil || current {
		return current, err
	}
	if logoID == brand.logoID && revision == brand.revision && brand.reusable() {
		return true, nil
	}
	return false, nil
}

func knownStatus(status string) bool {
	switch status {
	case "draft", "awaiting_payment", "live", "closed", "selection_closed", "cancelled":
		return true
	default:
		return false
	}
}

func uuidOK(value string) bool {
	return len(value) == 36 && strings.Count(value, "-") == 4
}

func likeSafe(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `%`, `\%`)
	value = strings.ReplaceAll(value, `_`, `\_`)
	return value
}

func nextRef(ctx context.Context, tx pgx.Tx, year int) (string, error) {
	var n int
	err := tx.QueryRow(ctx, `
		INSERT INTO campaign_reference_counters (business_year, last_number)
		VALUES ($1, 1)
		ON CONFLICT (business_year)
		DO UPDATE SET last_number = campaign_reference_counters.last_number + 1
		RETURNING last_number
	`, year).Scan(&n)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("VRY-%d-%03d", year, n), nil
}

func randomKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func shaHex(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
