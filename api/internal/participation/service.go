package participation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/selection"
)

var emailPattern = regexp.MustCompile(`^[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}$`)

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Service applies post-payment participation changes.
type Service struct {
	pool    *pgxpool.Pool
	finance *finance.Service
	authn   *auth.Service
	now     func() time.Time
}

func New(pool *pgxpool.Pool, quotes *finance.Service, authn *auth.Service, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, finance: quotes, authn: authn, now: now}
}

func (s *Service) nowUTC() time.Time { return s.now().UTC() }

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

type campaignRow struct {
	Status      string
	Version     int
	PublicRef   string
	Preference  string
	Deadline    *time.Time
	ArrivalFrom *time.Time
	ArrivalTo   *time.Time
	Mode        string
}

func (s *Service) lockCampaign(ctx context.Context, tx rowQuery, companyID, campaignID string) (campaignRow, error) {
	var row campaignRow
	err := tx.QueryRow(ctx, `
		SELECT status, version, public_ref, unclaimed_preference, selection_deadline, arrival_from, arrival_to, delivery_mode
		FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE
	`, campaignID, companyID).Scan(&row.Status, &row.Version, &row.PublicRef, &row.Preference, &row.Deadline, &row.ArrivalFrom, &row.ArrivalTo, &row.Mode)
	if errors.Is(err, pgx.ErrNoRows) {
		return campaignRow{}, platform.ErrNotFound
	}
	return row, err
}

func (s *Service) role(ctx context.Context, q rowQuery, userID, companyID string, write bool) error {
	var role, status string
	err := q.QueryRow(ctx, `SELECT role, status FROM memberships WHERE company_id=$1::uuid AND user_id=$2::uuid`, companyID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
		return platform.ErrNotFound
	}
	if err != nil {
		return err
	}
	switch role {
	case "owner", "hr_manager":
		return nil
	case "viewer":
		if write {
			return platform.ErrForbidden
		}
		return nil
	default:
		return platform.ErrForbidden
	}
}

func (s *Service) fresh(ctx context.Context, rawCookie string) error {
	if s.authn == nil {
		return platform.ErrForbidden
	}
	return s.authn.RequireFresh(ctx, rawCookie)
}

func (s *Service) audit(ctx context.Context, tx rowQuery, actor, companyID, action, entityType, entityID, requestID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	if requestID == "" {
		requestID = "participation"
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES (NULLIF($1, '')::uuid, $2::uuid, $3, $4, $5, $6, $7::jsonb)
	`, actor, companyID, action, entityType, entityID, requestID, raw)
	return err
}

func (s *Service) alert(ctx context.Context, tx rowQuery, eventType, entityType, entityID, summary, companyID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ($1, $2, $3, $4, '/internal/admin/participation', $5::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, eventType, entityType, entityID, summary, companyID)
	return err
}

func (s *Service) exception(ctx context.Context, tx rowQuery, companyID, campaignID, kind, notes string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO operational_exceptions (company_id, campaign_id, kind, notes)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		ON CONFLICT (campaign_id, kind) WHERE status = 'open' AND campaign_id IS NOT NULL DO NOTHING
	`, companyID, campaignID, kind, notes)
	return err
}

// Person is one campaign participant without a private address.
type Person struct {
	RecipientID         string `json:"recipientId"`
	Name                string `json:"name"`
	Email               string `json:"email"`
	Phone               string `json:"phone"`
	Lifecycle           string `json:"lifecycle"`
	State               string `json:"state"`
	EntitlementPaise    int64  `json:"entitlementPaise"`
	BandLabel           string `json:"bandLabel"`
	EmailVerified       bool   `json:"emailVerified"`
	OrderStatus         string `json:"orderStatus,omitempty"`
	OrderStatusLabel    string `json:"orderStatusLabel,omitempty"`
	ReselectionRequired bool   `json:"reselectionRequired"`
	DeliveryFollowUp    bool   `json:"deliveryFollowUpRequired"`
	InvitationStatus    string `json:"invitationStatus,omitempty"`
	ReminderCount       int    `json:"reminderCount"`
}

// Thanks is an employee acknowledgement without a private address.
type Thanks struct {
	RecipientName string `json:"recipientName"`
	Message       string `json:"message"`
	CreatedAt     string `json:"createdAt"`
}

// BandChoice is an active configured budget band.
type BandChoice struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	AmountPaise    int64  `json:"amountPaise"`
	EligibleGifts  int    `json:"eligibleGifts"`
	InApprovedPool bool   `json:"inApprovedPool"`
}

// OpenQuote is an unpaid incremental quotation.
type OpenQuote struct {
	ID                string `json:"id"`
	Reference         string `json:"reference"`
	TotalPaise        int64  `json:"totalPaise"`
	GiftSubtotalPaise int64  `json:"giftSubtotalPaise"`
	DeliveryPaise     int64  `json:"deliveryPaise"`
	TaxPaise          int64  `json:"taxPaise"`
	ExpiresAt         string `json:"expiresAt"`
}

// Unused separates historical principal from a cash outcome.
type Unused struct {
	HistoricalPrincipalPaise  *int64      `json:"historicalPrincipalPaise"`
	OutstandingPrincipalPaise int64       `json:"outstandingPrincipalPaise"`
	TaxAdjustmentPaise        *int64      `json:"taxAdjustmentPaise"`
	DeliveryAdjustmentPaise   *int64      `json:"deliveryAdjustmentPaise"`
	ApprovedSettlementPaise   *int64      `json:"approvedSettlementPaise"`
	Preference                string      `json:"preference"`
	PolicyConfigured          bool        `json:"policyConfigured"`
	PolicyProfile             string      `json:"policyProfile"`
	Note                      string      `json:"note"`
	Settlement                *Settlement `json:"settlement,omitempty"`
}

// Settlement is a manual voucher or refund record.
type Settlement struct {
	ID                string `json:"id"`
	Type              string `json:"type"`
	Status            string `json:"status"`
	AmountPaise       int64  `json:"amountPaise"`
	ExternalReference string `json:"externalReference,omitempty"`
	Notes             string `json:"notes,omitempty"`
	PolicyProfile     string `json:"policyProfile"`
	CompletedAt       string `json:"completedAt,omitempty"`
}

// View is the HR participation screen.
type View struct {
	CampaignID               string       `json:"campaignId"`
	Status                   string       `json:"status"`
	Version                  int          `json:"version"`
	PublicRef                string       `json:"publicRef"`
	Preference               string       `json:"unclaimedPreference"`
	PreferenceLabel          string       `json:"unclaimedLabel"`
	SelectionDeadline        string       `json:"selectionDeadline,omitempty"`
	ArrivalLabel             string       `json:"arrivalLabel"`
	FundedCount              int          `json:"fundedCount"`
	PendingCount             int          `json:"pendingCount"`
	SelectedCount            int          `json:"selectedCount"`
	ReselectionRequiredCount int          `json:"reselectionRequiredCount"`
	ThankYouCount            int          `json:"thankYouCount"`
	ProgressMessage          string       `json:"progressMessage"`
	ThankYous                []Thanks     `json:"thankYous"`
	Participants             []Person     `json:"participants"`
	Bands                    []BandChoice `json:"bands"`
	Unused                   Unused       `json:"unused"`
	OpenQuote                *OpenQuote   `json:"openQuote,omitempty"`
}

// UnusedForCompany returns unused and settlement fields for finance reporting.
func (s *Service) UnusedForCompany(ctx context.Context, userID, companyID, campaignID string) (Unused, error) {
	if err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return Unused{}, err
	}
	row, err := s.lockCampaign(ctx, s.pool, companyID, campaignID)
	if err != nil {
		return Unused{}, err
	}
	return s.unused(ctx, s.pool, companyID, campaignID, row.Preference)
}

// Get returns the participation screen for one company campaign.
func (s *Service) Get(ctx context.Context, userID, companyID, campaignID string) (View, error) {
	if err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return View{}, err
	}
	return s.load(ctx, s.pool, companyID, campaignID)
}

func (s *Service) load(ctx context.Context, q rowQuery, companyID, campaignID string) (View, error) {
	row, err := s.lockCampaign(ctx, q, companyID, campaignID)
	if err != nil {
		return View{}, err
	}
	view := View{
		CampaignID: campaignID, Status: row.Status, Version: row.Version, PublicRef: row.PublicRef,
		Preference: row.Preference, PreferenceLabel: preferenceLabel(row.Preference),
		ArrivalLabel: arrivalLabel(row), Participants: []Person{}, Bands: []BandChoice{},
	}
	if row.Deadline != nil {
		view.SelectionDeadline = row.Deadline.UTC().Format(time.RFC3339)
	}
	rows, err := q.Query(ctx, `
		SELECT r.id::text, r.name, COALESCE(cc.email, r.email_normalized), COALESCE(cc.phone, r.phone), p.lifecycle,
		  COALESCE(fp.state, CASE WHEN p.lifecycle = 'pending_funding' THEN 'pending' ELSE 'unfunded' END),
		  COALESCE(fp.entitlement_paise, 0), COALESCE(bb.label, ''),
		  COALESCE(cc.email_verified_at IS NOT NULL, true),
		  COALESCE(rcs.invitation_status, ''), COALESCE(rcs.reminder_count, 0)
		FROM campaign_participants p
		JOIN recipients r ON r.id = p.recipient_id AND r.company_id = p.company_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = p.campaign_id AND cc.recipient_id = p.recipient_id
		LEFT JOIN funded_participations fp ON fp.campaign_id = p.campaign_id AND fp.recipient_id = p.recipient_id
		LEFT JOIN budget_bands bb ON bb.id = COALESCE(p.override_band_id, r.band_id)
		LEFT JOIN recipient_communication_state rcs ON rcs.campaign_id = p.campaign_id AND rcs.recipient_id = p.recipient_id
		WHERE p.campaign_id = $1::uuid AND p.company_id = $2::uuid AND p.lifecycle <> 'withdrawn'
		ORDER BY p.lifecycle, r.name, r.email_normalized
	`, campaignID, companyID)
	if err != nil {
		return View{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var person Person
		var invitation string
		if err := rows.Scan(&person.RecipientID, &person.Name, &person.Email, &person.Phone, &person.Lifecycle, &person.State, &person.EntitlementPaise, &person.BandLabel, &person.EmailVerified, &invitation, &person.ReminderCount); err != nil {
			return View{}, err
		}
		if person.State == "funded" || person.State == "selected" {
			if invitation == "" {
				person.InvitationStatus = "pending"
			} else {
				person.InvitationStatus = invitation
			}
		}
		view.Participants = append(view.Participants, person)
		switch person.State {
		case "funded", "selected":
			if person.Lifecycle == "active" {
				view.FundedCount++
			}
		}
		if person.State == "selected" {
			view.SelectedCount++
		}
		if person.Lifecycle == "pending_funding" {
			view.PendingCount++
		}
	}
	if err := rows.Err(); err != nil {
		return View{}, err
	}
	bands, err := q.Query(ctx, `SELECT id::text, label, amount_paise FROM budget_bands WHERE active ORDER BY amount_paise, label`)
	if err != nil {
		return View{}, err
	}
	defer bands.Close()
	for bands.Next() {
		var band BandChoice
		if err := bands.Scan(&band.ID, &band.Label, &band.AmountPaise); err != nil {
			return View{}, err
		}
		count, pooled, err := s.giftCount(ctx, q, campaignID, band.ID)
		if err != nil {
			return View{}, err
		}
		band.EligibleGifts = count
		band.InApprovedPool = pooled
		view.Bands = append(view.Bands, band)
	}
	if err := bands.Err(); err != nil {
		return View{}, err
	}
	var quote OpenQuote
	var expires time.Time
	err = q.QueryRow(ctx, `
		SELECT id::text, reference, total_paise, gift_subtotal_paise, delivery_paise, tax_paise, expires_at
		FROM quotations
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND purpose='incremental' AND lifecycle_status='issued'
		ORDER BY version DESC LIMIT 1
	`, campaignID, companyID).Scan(&quote.ID, &quote.Reference, &quote.TotalPaise, &quote.GiftSubtotalPaise, &quote.DeliveryPaise, &quote.TaxPaise, &expires)
	if err == nil {
		quote.ExpiresAt = expires.UTC().Format(time.RFC3339)
		view.OpenQuote = &quote
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return View{}, err
	}
	unused, err := s.unused(ctx, q, companyID, campaignID, row.Preference)
	if err != nil {
		return View{}, err
	}
	view.Unused = unused
	view.ThankYous = []Thanks{}
	if err := s.selectionSummary(ctx, q, campaignID, &view); err != nil {
		return View{}, err
	}
	view.ProgressMessage = progressMessage(view, row.Deadline, s.nowUTC())
	return view, nil
}

func (s *Service) selectionSummary(ctx context.Context, q rowQuery, campaignID string, view *View) error {
	rows, err := q.Query(ctx, `
		SELECT go.recipient_id::text, go.status, gs.needs_reselection, go.committed_at IS NOT NULL
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		WHERE go.campaign_id=$1::uuid
	`, campaignID)
	if err != nil {
		return err
	}
	defer rows.Close()
	statusByRecipient := map[string]string{}
	reselect := map[string]bool{}
	followUp := map[string]bool{}
	for rows.Next() {
		var recipient, status string
		var needs, committed bool
		if err := rows.Scan(&recipient, &status, &needs, &committed); err != nil {
			return err
		}
		statusByRecipient[recipient] = status
		if needs && !committed {
			reselect[recipient] = true
			view.ReselectionRequiredCount++
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	exceptionRows, err := q.Query(ctx, `
		SELECT kind FROM operational_exceptions
		WHERE campaign_id=$1::uuid AND status='open' AND kind LIKE 'delivery_follow_up:%'
	`, campaignID)
	if err != nil {
		return err
	}
	for exceptionRows.Next() {
		var kind string
		if err := exceptionRows.Scan(&kind); err != nil {
			exceptionRows.Close()
			return err
		}
		orderID := strings.TrimPrefix(kind, "delivery_follow_up:")
		var recipient string
		if err := q.QueryRow(ctx, `SELECT recipient_id::text FROM gift_orders WHERE id=$1::uuid`, orderID).Scan(&recipient); err == nil {
			followUp[recipient] = true
		}
	}
	exceptionRows.Close()
	if err := exceptionRows.Err(); err != nil {
		return err
	}
	for i := range view.Participants {
		view.Participants[i].OrderStatus = statusByRecipient[view.Participants[i].RecipientID]
		view.Participants[i].OrderStatusLabel = selection.StatusLabel(view.Participants[i].OrderStatus)
		view.Participants[i].ReselectionRequired = reselect[view.Participants[i].RecipientID]
		view.Participants[i].DeliveryFollowUp = followUp[view.Participants[i].RecipientID]
	}
	thanks, err := q.Query(ctx, `
		SELECT r.name, t.message, t.created_at
		FROM thank_you_acknowledgements t
		JOIN recipients r ON r.id = t.recipient_id
		WHERE t.campaign_id=$1::uuid
		ORDER BY t.created_at
	`, campaignID)
	if err != nil {
		return err
	}
	defer thanks.Close()
	for thanks.Next() {
		var item Thanks
		var at time.Time
		if err := thanks.Scan(&item.RecipientName, &item.Message, &at); err != nil {
			return err
		}
		item.CreatedAt = at.UTC().Format(time.RFC3339)
		view.ThankYous = append(view.ThankYous, item)
	}
	view.ThankYouCount = len(view.ThankYous)
	return thanks.Err()
}

func progressMessage(view View, deadline *time.Time, now time.Time) string {
	if view.ReselectionRequiredCount > 0 {
		return "A gift needs a replacement before it can be prepared."
	}
	if view.FundedCount > 0 && view.SelectedCount == view.FundedCount && view.PendingCount == 0 {
		return "All gifts chosen. We're preparing your order."
	}
	if view.SelectedCount < view.FundedCount {
		days := 0
		if deadline != nil {
			days = int(deadline.Sub(now).Hours() / 24)
			if days < 0 {
				days = 0
			}
		}
		return fmt.Sprintf("%d of %d have chosen. Deadline in %d days. Varyaa will remind the rest before the deadline.", view.SelectedCount, view.FundedCount, days)
	}
	return "Nothing needed from you."
}

func (s *Service) unused(ctx context.Context, q rowQuery, companyID, campaignID, preference string) (Unused, error) {
	out := Unused{
		Preference: preference, PolicyProfile: "unconfigured",
		Note: "Unused gift principal is the funded amount of unclaimed gifts. It is not a cash refund. Tax and delivery adjustments stay unset until the client and CA approve them.",
	}
	var historical int64
	var found bool
	err := q.QueryRow(ctx, `
		SELECT gift_principal_paise FROM unused_calculations
		WHERE campaign_id=$1::uuid ORDER BY cutoff_at DESC LIMIT 1
	`, campaignID).Scan(&historical)
	if err == nil {
		found = true
		out.HistoricalPrincipalPaise = &historical
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Unused{}, err
	}
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(entitlement_paise), 0) FROM funded_participations
		WHERE campaign_id=$1::uuid AND company_id=$2::uuid AND state='expired'
	`, campaignID, companyID).Scan(&out.OutstandingPrincipalPaise); err != nil {
		return Unused{}, err
	}
	_ = found
	pricing, err := s.financePolicy(ctx, q)
	if err != nil {
		return Unused{}, err
	}
	out.PolicyProfile = pricing.profile
	out.PolicyConfigured = pricing.ok
	var settlement Settlement
	var completed *time.Time
	err = q.QueryRow(ctx, `
		SELECT id::text, settlement_type, status, amount_paise, external_reference, notes, policy_profile, completed_at
		FROM manual_settlements WHERE campaign_id=$1::uuid
	`, campaignID).Scan(&settlement.ID, &settlement.Type, &settlement.Status, &settlement.AmountPaise, &settlement.ExternalReference, &settlement.Notes, &settlement.PolicyProfile, &completed)
	if err == nil {
		if completed != nil {
			settlement.CompletedAt = completed.UTC().Format(time.RFC3339)
		}
		if settlement.Status == "completed" {
			out.ApprovedSettlementPaise = &settlement.AmountPaise
		}
		out.Settlement = &settlement
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Unused{}, err
	}
	return out, nil
}

type policy struct {
	profile string
	version int
	ok      bool
}

func (s *Service) financePolicy(ctx context.Context, q rowQuery) (policy, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT value FROM platform_settings WHERE key='commercial_pricing'`).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return policy{profile: "unconfigured"}, nil
	}
	if err != nil {
		return policy{}, err
	}
	var body struct {
		Profile string `json:"profile"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return policy{profile: "unconfigured"}, nil
	}
	ok := body.Profile == "approved" || body.Profile == "local_fixture"
	return policy{profile: body.Profile, version: body.Version, ok: ok}, nil
}

func preferenceLabel(value string) string {
	if value == "refund" {
		return "Refund"
	}
	return "Guaranteed Gift / Voucher"
}

func arrivalLabel(row campaignRow) string {
	if row.ArrivalFrom != nil && row.ArrivalTo != nil {
		return "Estimated arrival " + row.ArrivalFrom.Format("2 Jan 2006") + " to " + row.ArrivalTo.Format("2 Jan 2006")
	}
	if row.Deadline == nil {
		return ""
	}
	day := row.Deadline.In(platform.BusinessLocation).Add(-time.Second)
	parsed, ok := campaign.ParseDate(day.Format("2006-01-02"))
	if !ok {
		return ""
	}
	return campaign.Project(row.Deadline.UTC(), &parsed, nil, false).ArrivalLabel
}

func normalizeEmail(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func emailOK(value string) bool {
	return len(value) <= 254 && emailPattern.MatchString(value)
}

func phoneOK(value string) bool {
	digits := 0
	for i, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && i == 0:
		case r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return false
		}
	}
	return digits >= 10 && digits <= 15 && len(value) <= 32
}

func changeable(row campaignRow, now time.Time) error {
	if row.Status == "cancelled" {
		return fail(http.StatusConflict, "campaign_cancelled", "This campaign has been cancelled.")
	}
	if row.Status != "live" || row.Deadline == nil || !now.Before(*row.Deadline) {
		return fail(http.StatusConflict, "deadline_passed", "Changes are closed because the selection deadline has passed.")
	}
	return nil
}

type pricedMember struct {
	RecipientID string
	BandID      string
	BandLabel   string
	Amount      int64
}

func revisionOf(members []pricedMember, result finance.Result, version int, deadline time.Time) string {
	sorted := append([]pricedMember(nil), members...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RecipientID < sorted[j].RecipientID })
	parts := []string{
		deadline.UTC().Format(time.RFC3339), strconv.Itoa(version),
		strconv.FormatInt(result.GiftSubtotalPaise, 10), strconv.FormatInt(result.DeliveryPaise, 10),
		strconv.FormatInt(result.TaxPaise, 10), strconv.FormatInt(result.TotalPaise, 10),
	}
	for _, member := range sorted {
		parts = append(parts, member.RecipientID+"|"+member.BandID+"|"+strconv.FormatInt(member.Amount, 10))
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

func (s *Service) giftCount(ctx context.Context, q rowQuery, campaignID, bandID string) (int, bool, error) {
	var frozen int
	if err := q.QueryRow(ctx, `
		SELECT count(DISTINCT qp.product_id)
		FROM quotation_products qp
		JOIN quotations q ON q.id = qp.quotation_id
		WHERE q.campaign_id=$1::uuid AND q.purpose='initial' AND q.lifecycle_status='settled' AND qp.band_id=$2::uuid
	`, campaignID, bandID).Scan(&frozen); err != nil {
		return 0, false, err
	}
	if frozen >= 2 {
		return frozen, true, nil
	}
	var live int
	err := q.QueryRow(ctx, `
		SELECT count(DISTINCT p.id)
		FROM products p
		WHERE p.band_id=$1::uuid AND p.active AND p.in_stock AND p.campaign_price_paise > 0
		  AND NOT EXISTS (
		    SELECT 1 FROM campaign_gift_exclusions e WHERE e.campaign_id=$2::uuid AND e.product_id=p.id
		  )
	`, bandID, campaignID).Scan(&live)
	return live, false, err
}
