package selection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/files"
	"varyaa/api/internal/platform"
)

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Service is the recipient gift journey. Identity comes from the verified session email.
type Service struct {
	pool  *pgxpool.Pool
	now   func() time.Time
	files files.Store
}

func New(pool *pgxpool.Pool, now func() time.Time, blobs files.Store) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{pool: pool, now: now, files: blobs}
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

type participant struct {
	CampaignID     string
	FundedID       string
	State          string
	QuoteID        string
	RecipientID    string
	CompanyID      string
	Entitlement    int64
	CampaignStatus string
	Lifecycle      string
	DeliveryMode   string
	OfficeID       string
	Deadline       *time.Time
	PublicRef      string
	Greeting       string
	CampaignName   string
	CompanyName    string
	Occasion       string
	LogoID         string
	ArrivalFrom    *time.Time
	ArrivalTo      *time.Time
	RecipientName  string
	Phone          string
	Line1          string
	Line2          string
	City           string
	StateName      string
	PIN            string
}

// Variant is one product option without a price.
type Variant struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Value     string `json:"value"`
	Available bool   `json:"available"`
}

// Gift is the employee view of one approved product.
type Gift struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Bundle      []string  `json:"bundle"`
	InStock     bool      `json:"inStock"`
	Fulfilment  string    `json:"fulfilment"`
	ImageIDs    []string  `json:"imageIds"`
	Variants    []Variant `json:"variants"`
}

// Address is a recipient-confirmed delivery. It is not an HR profile.
type Address struct {
	Name           string `json:"name"`
	Phone          string `json:"phone"`
	AlternatePhone string `json:"alternatePhone,omitempty"`
	Line1          string `json:"line1"`
	Line2          string `json:"line2,omitempty"`
	Landmark       string `json:"landmark,omitempty"`
	City           string `json:"city"`
	State          string `json:"state"`
	PIN            string `json:"pin"`
}

// OfficeView is the company office copied for the employee.
type OfficeView struct {
	Label string `json:"label"`
	Line1 string `json:"line1"`
	Line2 string `json:"line2,omitempty"`
	City  string `json:"city"`
	State string `json:"state"`
	PIN   string `json:"pin"`
	Note  string `json:"note"`
}

// CampaignCard is one campaign the verified recipient may see.
type CampaignCard struct {
	ID                  string      `json:"id"`
	PublicRef           string      `json:"publicRef"`
	CompanyName         string      `json:"companyName"`
	Initials            string      `json:"initials"`
	HasLogo             bool        `json:"hasLogo"`
	Greeting            string      `json:"greeting"`
	Headline            string      `json:"headline"`
	Instruction         string      `json:"instruction"`
	Inclusion           string      `json:"inclusion"`
	Occasion            string      `json:"occasion"`
	ChooseBy            string      `json:"chooseBy"`
	Deadline            string      `json:"deadline"`
	Status              string      `json:"status"`
	StatusLabel         string      `json:"statusLabel"`
	Action              string      `json:"action"`
	ActionLabel         string      `json:"actionLabel"`
	DeliveryMode        string      `json:"deliveryMode"`
	AreasLabel          string      `json:"areasLabel"`
	ArrivalLabel        string      `json:"arrivalLabel"`
	ReviewWarning       string      `json:"reviewWarning"`
	OrderID             string      `json:"orderId,omitempty"`
	OrderReference      string      `json:"orderReference,omitempty"`
	ReselectionRequired bool        `json:"reselectionRequired"`
	PreviousGift        string      `json:"previousGift,omitempty"`
	CanChoose           bool        `json:"canChoose"`
	CanTrack            bool        `json:"canTrack"`
	ShowCategoryChips   bool        `json:"showCategoryChips"`
	Office              *OfficeView `json:"office,omitempty"`
	Prefill             *Address    `json:"prefill,omitempty"`
	DigitalNote         string      `json:"digitalNote,omitempty"`
}

// GiftPage is the collection for one campaign.
type GiftPage struct {
	Campaign CampaignCard `json:"campaign"`
	Gifts    []Gift       `json:"gifts"`
}

// HistoryEntry is one recipient-visible status change.
type HistoryEntry struct {
	Status    string `json:"status"`
	Label     string `json:"label"`
	CreatedAt string `json:"createdAt"`
}

// OrderView is the employee order. It has no price and no other person's data.
type OrderView struct {
	ID             string         `json:"id"`
	Reference      string         `json:"reference"`
	CampaignID     string         `json:"campaignId"`
	CompanyName    string         `json:"companyName"`
	ProductName    string         `json:"productName"`
	VariantLabel   string         `json:"variantLabel,omitempty"`
	Bundle         []string       `json:"bundle"`
	ImageIDs       []string       `json:"imageIds"`
	DeliveryMode   string         `json:"deliveryMode"`
	DeliveryWindow string         `json:"deliveryWindow"`
	Status         string         `json:"status"`
	StatusLabel    string         `json:"statusLabel"`
	DeliveredAt    string         `json:"deliveredAt,omitempty"`
	SelectedAt     string         `json:"selectedAt"`
	Address        *Address       `json:"address,omitempty"`
	Office         *OfficeView    `json:"office,omitempty"`
	History        []HistoryEntry `json:"history"`
	ThankYouReady  bool           `json:"thankYouReady"`
	ThankYouSent   bool           `json:"thankYouSent"`
	Repeated       bool           `json:"repeated"`
	Reselection    bool           `json:"reselectionRequired"`
}

// ConfirmInput is the binding selection.
type ConfirmInput struct {
	ProductID      string  `json:"productId"`
	VariantID      string  `json:"variantId"`
	IdempotencyKey string  `json:"idempotencyKey"`
	OfficeID       string  `json:"officeId"`
	Delivery       Address `json:"delivery"`
}

// DeliveryResult is a PIN check before confirmation.
type DeliveryResult struct {
	OK         bool   `json:"ok"`
	AreasLabel string `json:"areasLabel"`
	Message    string `json:"message,omitempty"`
}

const accessSQL = `
	SELECT c.id::text, fp.id::text, fp.state, fp.quotation_id::text, fp.recipient_id::text, fp.company_id::text, fp.entitlement_paise,
	  c.status, c.delivery_mode, COALESCE(c.office_id::text, ''), c.selection_deadline, c.public_ref,
	  COALESCE(NULLIF(c.greeting, ''), NULLIF(co.greeting, ''), 'Thank you for being part of our team.'),
	  c.name, co.display_name, oc.name, COALESCE(c.logo_file_id::text, ''), c.arrival_from, c.arrival_to,
	  r.name, COALESCE(cc.phone, r.phone), r.address_line_1, r.address_line_2, r.city, r.state, r.pin
	FROM funded_participations fp
	JOIN campaigns c ON c.id = fp.campaign_id AND c.company_id = fp.company_id
	JOIN companies co ON co.id = c.company_id
	JOIN occasions oc ON oc.id = c.occasion_id
	JOIN recipients r ON r.id = fp.recipient_id AND r.company_id = fp.company_id
	JOIN campaign_participants p ON p.campaign_id = c.id AND p.recipient_id = r.id AND p.lifecycle = 'active'
	LEFT JOIN campaign_contacts cc ON cc.campaign_id = c.id AND cc.recipient_id = r.id
	WHERE fp.state IN ('funded', 'selected', 'expired', 'settled')
	  AND c.status IN ('live', 'selection_closed')
	  AND lower(COALESCE(cc.email, r.email_normalized)) = $1
	  AND (cc.recipient_id IS NULL OR cc.email_verified_at IS NOT NULL)
`

func scanParticipant(row pgx.Row) (participant, error) {
	var item participant
	err := row.Scan(
		&item.CampaignID, &item.FundedID, &item.State, &item.QuoteID, &item.RecipientID, &item.CompanyID, &item.Entitlement,
		&item.CampaignStatus, &item.DeliveryMode, &item.OfficeID, &item.Deadline, &item.PublicRef,
		&item.Greeting, &item.CampaignName, &item.CompanyName, &item.Occasion, &item.LogoID,
		&item.ArrivalFrom, &item.ArrivalTo, &item.RecipientName, &item.Phone,
		&item.Line1, &item.Line2, &item.City, &item.StateName, &item.PIN,
	)
	if err == nil {
		item.Lifecycle = "active"
	}
	return item, err
}

// Campaigns lists campaigns for the verified mailbox.
func (s *Service) Campaigns(ctx context.Context, email string) ([]CampaignCard, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	rows, err := s.pool.Query(ctx, accessSQL+` ORDER BY c.activated_at DESC NULLS LAST, c.public_ref`, email)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CampaignCard
	for rows.Next() {
		item, err := scanParticipant(rows)
		if err != nil {
			return nil, err
		}
		card, err := s.card(ctx, s.pool, item)
		if err != nil {
			return nil, err
		}
		out = append(out, card)
	}
	if out == nil {
		out = []CampaignCard{}
	}
	return out, rows.Err()
}

// Campaign returns one owned campaign.
func (s *Service) Campaign(ctx context.Context, email, campaignID string) (CampaignCard, error) {
	item, err := s.one(ctx, s.pool, email, campaignID)
	if err != nil {
		return CampaignCard{}, err
	}
	return s.card(ctx, s.pool, item)
}

// Gifts returns the funded exact-band pool.
func (s *Service) Gifts(ctx context.Context, email, campaignID string) (GiftPage, error) {
	item, err := s.one(ctx, s.pool, email, campaignID)
	if err != nil {
		return GiftPage{}, err
	}
	gifts, err := s.gifts(ctx, s.pool, item)
	if err != nil {
		return GiftPage{}, err
	}
	card, err := s.card(ctx, s.pool, item)
	if err != nil {
		return GiftPage{}, err
	}
	card.ShowCategoryChips = ShowCategoryChips(len(gifts))
	if card.ReselectionRequired && !hasStock(gifts, "") {
		_ = s.escalate(ctx, item, "No eligible replacement remains in the approved collection.")
	}
	return GiftPage{Campaign: card, Gifts: gifts}, nil
}

// Gift returns one eligible product.
func (s *Service) Gift(ctx context.Context, email, campaignID, productID string) (Gift, error) {
	item, err := s.one(ctx, s.pool, email, campaignID)
	if err != nil {
		return Gift{}, err
	}
	gifts, err := s.gifts(ctx, s.pool, item)
	if err != nil {
		return Gift{}, err
	}
	for _, gift := range gifts {
		if gift.ID == productID {
			return gift, nil
		}
	}
	return Gift{}, platform.ErrNotFound
}

// ValidateDelivery checks a physical PIN against configured areas.
func (s *Service) ValidateDelivery(ctx context.Context, email, campaignID, pin string) (DeliveryResult, error) {
	if _, err := s.one(ctx, s.pool, email, campaignID); err != nil {
		return DeliveryResult{}, err
	}
	areas, err := s.areas(ctx, s.pool)
	if err != nil {
		return DeliveryResult{}, err
	}
	ok, err := s.pinAllowed(ctx, s.pool, pin)
	if err != nil {
		return DeliveryResult{}, err
	}
	result := DeliveryResult{OK: ok, AreasLabel: AreasSentence(areas)}
	if !ok {
		result.Message = InvalidPINMessage
	}
	return result, nil
}

// Confirm binds one gift to one funded entitlement.
func (s *Service) Confirm(ctx context.Context, email, campaignID, actor string, in ConfirmInput) (OrderView, error) {
	var view OrderView
	err := s.tx(ctx, func(tx pgx.Tx) error {
		item, err := s.lockOne(ctx, tx, email, campaignID)
		if err != nil {
			return err
		}
		existing, found, err := s.lockOrder(ctx, tx, item.FundedID)
		if err != nil {
			return err
		}
		if found {
			return s.replay(ctx, tx, item, existing, in, &view)
		}
		if err := s.selectable(item); err != nil {
			return err
		}
		gift, variantID, variantLabel, err := s.lockGift(ctx, tx, item, in.ProductID, in.VariantID)
		if err != nil {
			return err
		}
		mode, err := s.delivery(ctx, tx, item, gift, in)
		if err != nil {
			return err
		}
		selectionID, err := s.insertSelection(ctx, tx, item, gift, variantID, variantLabel, mode, 1, false)
		if err != nil {
			return err
		}
		reference, err := s.nextReference(ctx, tx)
		if err != nil {
			return err
		}
		window := arrivalLabel(item)
		var orderID string
		err = tx.QueryRow(ctx, `
			INSERT INTO gift_orders (
			  reference, selection_id, funded_participation_id, campaign_id, company_id, recipient_id,
			  status, delivery_window, idempotency_key
			) VALUES ($1, $2::uuid, $3::uuid, $4::uuid, $5::uuid, $6::uuid, 'selected', $7, $8)
			RETURNING id::text
		`, reference, selectionID, item.FundedID, campaignID, item.CompanyID, item.RecipientID, window, strings.TrimSpace(in.IdempotencyKey)).Scan(&orderID)
		if err != nil {
			return err
		}
		if err := s.recordDelivery(ctx, tx, item, selectionID, orderID, mode, in); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO gift_order_status_history (order_id, status, actor_user_id, note)
			VALUES ($1::uuid, 'selected', NULLIF($2, '')::uuid, 'Gift confirmed')
		`, orderID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO gift_commitments (funded_participation_id, campaign_id, company_id, recipient_id, committed_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5)
			ON CONFLICT (funded_participation_id) DO NOTHING
		`, item.FundedID, campaignID, item.CompanyID, item.RecipientID, s.nowUTC()); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE funded_participations SET state='selected' WHERE id=$1::uuid AND state='funded'`, item.FundedID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fail(http.StatusConflict, "selection_closed", "This entitlement was already used.")
		}
		if err := s.audit(ctx, tx, actor, item.CompanyID, "selection.confirmed", "gift_order", orderID, map[string]any{
			"campaignId": campaignID, "productId": gift.ID, "deliveryMode": mode,
		}); err != nil {
			return err
		}
		if err := s.alert(ctx, tx, "selection.confirmed", "gift_order", orderID, "An employee confirmed a gift.", item.CompanyID); err != nil {
			return err
		}
		view, err = s.orderByID(ctx, tx, email, orderID)
		return err
	})
	return view, err
}

// Replace confirms one pre-commitment substitute.
func (s *Service) Replace(ctx context.Context, email, campaignID, actor string, in ConfirmInput) (OrderView, error) {
	var view OrderView
	err := s.tx(ctx, func(tx pgx.Tx) error {
		item, err := s.lockOne(ctx, tx, email, campaignID)
		if err != nil {
			return err
		}
		if item.State != "selected" {
			return fail(http.StatusConflict, "selection_closed", "Choose a gift before requesting a replacement.")
		}
		order, found, err := s.lockOrder(ctx, tx, item.FundedID)
		if err != nil || !found {
			if !found {
				return fail(http.StatusConflict, "selection_closed", "This gift cannot be replaced.")
			}
			return err
		}
		var selectionID, productName string
		var version int
		var needs bool
		var committed *time.Time
		err = tx.QueryRow(ctx, `
			SELECT gs.id::text, gs.product_name, gs.version, gs.needs_reselection, go.committed_at
			FROM gift_selections gs
			JOIN gift_orders go ON go.funded_participation_id = gs.funded_participation_id
			WHERE gs.funded_participation_id=$1::uuid AND gs.status='active'
			FOR UPDATE OF gs
		`, item.FundedID).Scan(&selectionID, &productName, &version, &needs, &committed)
		if err != nil {
			return err
		}
		if committed != nil {
			return fail(http.StatusConflict, "committed", "This order is already committed. Varyaa will handle a substitution manually.")
		}
		if !needs {
			return fail(http.StatusConflict, "selection_closed", "This gift does not need a replacement.")
		}
		if item.Deadline == nil || !s.nowUTC().Before(*item.Deadline) || item.CampaignStatus != "live" {
			if err := s.markEscalated(ctx, tx, selectionID); err != nil {
				return err
			}
			return fail(http.StatusConflict, "selection_closed", "The selection deadline has passed. Varyaa will review this replacement.")
		}
		gift, variantID, variantLabel, err := s.lockGift(ctx, tx, item, in.ProductID, in.VariantID)
		if err != nil {
			return err
		}
		mode, err := s.delivery(ctx, tx, item, gift, in)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE gift_selections SET status='historical', superseded_at=$2, needs_reselection=false WHERE id=$1::uuid AND status='active'
		`, selectionID, s.nowUTC()); err != nil {
			return err
		}
		nextID, err := s.insertSelection(ctx, tx, item, gift, variantID, variantLabel, mode, version+1, false)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE gift_orders SET selection_id=$2::uuid WHERE id=$1::uuid`, order.ID, nextID); err != nil {
			return err
		}
		if err := s.recordDelivery(ctx, tx, item, nextID, order.ID, mode, in); err != nil {
			return err
		}
		var exceptionID string
		err = tx.QueryRow(ctx, `
			UPDATE stock_exceptions SET status='resolved', resolved_at=$2
			WHERE selection_id=$1::uuid AND status='open'
			RETURNING id::text
		`, selectionID, s.nowUTC()).Scan(&exceptionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fail(http.StatusConflict, "selection_closed", "This replacement was already recorded.")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO reselections (stock_exception_id, previous_selection_id, replacement_selection_id)
			VALUES ($1::uuid, $2::uuid, $3::uuid)
		`, exceptionID, selectionID, nextID); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, actor, item.CompanyID, "selection.replaced", "gift_order", order.ID, map[string]any{
			"campaignId": campaignID, "productId": gift.ID, "previous": productName,
		}); err != nil {
			return err
		}
		if err := s.alert(ctx, tx, "selection.replaced", "gift_selection", nextID, "An employee confirmed a replacement gift.", item.CompanyID); err != nil {
			return err
		}
		view, err = s.orderByID(ctx, tx, email, order.ID)
		return err
	})
	return view, err
}

// Thank records one acknowledgement.
func (s *Service) Thank(ctx context.Context, email, campaignID, actor string) (OrderView, error) {
	var view OrderView
	err := s.tx(ctx, func(tx pgx.Tx) error {
		item, err := s.lockOne(ctx, tx, email, campaignID)
		if err != nil {
			return err
		}
		order, found, err := s.lockOrder(ctx, tx, item.FundedID)
		if err != nil || !found || item.State != "selected" {
			return fail(http.StatusConflict, "not_confirmed", "Send a thank-you after your gift is confirmed.")
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO thank_you_acknowledgements (company_id, campaign_id, recipient_id, funded_participation_id, message)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5)
			ON CONFLICT (campaign_id, recipient_id) DO NOTHING
		`, item.CompanyID, campaignID, item.RecipientID, item.FundedID, ThankYouMessage)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			if err := s.audit(ctx, tx, actor, item.CompanyID, "selection.thank_you", "campaign", campaignID, map[string]any{"recipientId": item.RecipientID}); err != nil {
				return err
			}
			if err := s.alert(ctx, tx, "selection.thank_you", "thank_you", item.FundedID, "An employee sent a thank-you.", item.CompanyID); err != nil {
				return err
			}
		}
		view, err = s.orderByID(ctx, tx, email, order.ID)
		view.Repeated = tag.RowsAffected() == 0
		return err
	})
	return view, err
}

// Orders lists the caller's orders.
func (s *Service) Orders(ctx context.Context, email string) ([]OrderView, error) {
	cards, err := s.Campaigns(ctx, email)
	if err != nil {
		return nil, err
	}
	var out []OrderView
	for _, card := range cards {
		if card.OrderID == "" {
			continue
		}
		view, err := s.Order(ctx, email, card.OrderID)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	if out == nil {
		out = []OrderView{}
	}
	return out, nil
}

// Order returns one order owned by the verified recipient.
func (s *Service) Order(ctx context.Context, email, orderID string) (OrderView, error) {
	return s.orderByID(ctx, s.pool, email, orderID)
}

// SetOrderStatus is the Phase 15 boundary. It records history and never clears commitment.
func (s *Service) SetOrderStatus(ctx context.Context, actor, orderID, status, note string) (OrderView, error) {
	return s.SetOrderStatusWithGuard(ctx, actor, orderID, status, note, "")
}

// SetOrderStatusWithGuard optionally rejects concurrent writes using the client copy of updated_at.
func (s *Service) SetOrderStatusWithGuard(ctx context.Context, actor, orderID, status, note, expectedUpdated string) (OrderView, error) {
	var email string
	err := s.tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT lower(COALESCE(cc.email, r.email_normalized))
			FROM gift_orders go
			JOIN recipients r ON r.id = go.recipient_id
			LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
			WHERE go.id=$1::uuid
		`, orderID).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		_, err = s.applyOrderStatus(ctx, tx, actor, orderID, status, note, expectedUpdated)
		return err
	})
	if err != nil {
		return OrderView{}, err
	}
	return s.Order(ctx, email, orderID)
}

// Logo opens the campaign logo for a participant of that campaign.
func (s *Service) Logo(ctx context.Context, email, campaignID string) ([]byte, string, error) {
	item, err := s.one(ctx, s.pool, email, campaignID)
	if err != nil {
		return nil, "", err
	}
	if item.LogoID == "" || s.files == nil {
		return nil, "", platform.ErrNotFound
	}
	var key, content string
	err = s.pool.QueryRow(ctx, `SELECT storage_key, content_type FROM file_metadata WHERE id=$1::uuid AND company_id=$2::uuid`, item.LogoID, item.CompanyID).Scan(&key, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", platform.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	body, err := s.files.Open(ctx, key)
	return body, content, err
}

// FlagUnavailable marks confirmed gifts when a product leaves the selectable catalogue.
func (s *Service) FlagUnavailable(ctx context.Context, tx pgx.Tx, productID string) error {
	rows, err := tx.Query(ctx, `
		SELECT gs.id::text, gs.campaign_id::text, gs.company_id::text, go.id::text, go.committed_at IS NOT NULL
		FROM gift_selections gs
		JOIN gift_orders go ON go.funded_participation_id = gs.funded_participation_id
		WHERE gs.product_id=$1::uuid AND gs.status='active'
		FOR UPDATE OF gs, go
	`, productID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type hit struct {
		selection, campaign, company, order string
		committed                           bool
	}
	var hits []hit
	for rows.Next() {
		var item hit
		if err := rows.Scan(&item.selection, &item.campaign, &item.company, &item.order, &item.committed); err != nil {
			return err
		}
		hits = append(hits, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range hits {
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stock_exceptions WHERE selection_id=$1::uuid AND status='open')`, item.selection).Scan(&open); err != nil {
			return err
		}
		if open {
			continue
		}
		phase := "pre_commitment"
		status := "open"
		if item.committed {
			phase = "post_commitment"
			status = "escalated"
		} else if _, err := tx.Exec(ctx, `UPDATE gift_selections SET needs_reselection=true WHERE id=$1::uuid AND status='active'`, item.selection); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_exceptions (company_id, campaign_id, selection_id, order_id, product_id, phase, status)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5::uuid, $6, $7)
		`, item.company, item.campaign, item.selection, item.order, productID, phase, status); err != nil {
			return err
		}
		kind := "stock:" + item.selection
		if _, err := tx.Exec(ctx, `
			INSERT INTO operational_exceptions (company_id, campaign_id, kind, notes)
			VALUES ($1::uuid, $2::uuid, $3, $4)
			ON CONFLICT (campaign_id, kind) WHERE status = 'open' AND campaign_id IS NOT NULL DO NOTHING
		`, item.company, item.campaign, kind, "Selected gift is unavailable."); err != nil {
			return err
		}
		if err := s.alert(ctx, tx, "selection.stock_exception", "gift_selection", item.selection, "A confirmed gift needs availability follow-up.", item.company); err != nil {
			return err
		}
	}
	return s.flagPool(ctx, tx, productID)
}

func (s *Service) flagPool(ctx context.Context, tx pgx.Tx, productID string) error {
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT q.id::text, q.campaign_id::text, q.company_id::text, qp.campaign_price_paise
		FROM quotation_products qp
		JOIN quotations q ON q.id = qp.quotation_id
		JOIN campaigns c ON c.id = q.campaign_id
		WHERE qp.product_id=$1::uuid AND c.status IN ('live', 'selection_closed')
	`, productID)
	if err != nil {
		return err
	}
	type poolBand struct {
		quote, campaign, company string
		amount                   int64
	}
	var bands []poolBand
	for rows.Next() {
		var item poolBand
		if err := rows.Scan(&item.quote, &item.campaign, &item.company, &item.amount); err != nil {
			rows.Close()
			return err
		}
		bands = append(bands, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, item := range bands {
		var count int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM quotation_products qp
			JOIN products p ON p.id = qp.product_id
			WHERE qp.quotation_id=$1::uuid AND qp.campaign_price_paise=$2 AND p.active AND p.in_stock
		`, item.quote, item.amount).Scan(&count); err != nil {
			return err
		}
		if count >= 2 {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO operational_exceptions (company_id, campaign_id, kind, notes)
			VALUES ($1::uuid, $2::uuid, 'pool_below_minimum', 'Fewer than two gifts remain available in an approved budget collection. Entitlements were not changed.')
			ON CONFLICT (campaign_id, kind) WHERE status = 'open' AND campaign_id IS NOT NULL DO NOTHING
		`, item.company, item.campaign); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) one(ctx context.Context, q rowQuery, email, campaignID string) (participant, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	item, err := scanParticipant(q.QueryRow(ctx, accessSQL+` AND c.id=$2::uuid`, email, campaignID))
	if errors.Is(err, pgx.ErrNoRows) {
		return participant{}, platform.ErrNotFound
	}
	return item, err
}

func (s *Service) lockOne(ctx context.Context, tx pgx.Tx, email, campaignID string) (participant, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var companyID string
	err := tx.QueryRow(ctx, `
		SELECT c.company_id::text
		FROM campaigns c
		JOIN funded_participations fp ON fp.campaign_id = c.id
		JOIN recipients r ON r.id = fp.recipient_id
		LEFT JOIN campaign_contacts cc ON cc.campaign_id = c.id AND cc.recipient_id = r.id
		WHERE c.id=$2::uuid AND lower(COALESCE(cc.email, r.email_normalized)) = $1
		LIMIT 1
	`, email, campaignID).Scan(&companyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return participant{}, platform.ErrNotFound
	}
	if err != nil {
		return participant{}, err
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, campaignID, companyID); err != nil {
		return participant{}, err
	}
	item, err := s.one(ctx, tx, email, campaignID)
	if err != nil {
		return participant{}, err
	}
	if err := tx.QueryRow(ctx, `SELECT state FROM funded_participations WHERE id=$1::uuid FOR UPDATE`, item.FundedID).Scan(&item.State); err != nil {
		return participant{}, err
	}
	return item, nil
}

func (s *Service) selectable(item participant) error {
	if item.State == "settled" || item.State == "superseded" || item.Lifecycle != "active" {
		return fail(http.StatusConflict, "selection_closed", "This participant cannot choose a gift.")
	}
	if item.State != "funded" {
		return fail(http.StatusConflict, "selection_closed", "This entitlement was already used.")
	}
	if item.CampaignStatus != "live" || item.Deadline == nil || !s.nowUTC().Before(*item.Deadline) {
		return fail(http.StatusConflict, "selection_closed", "Gift selection is closed.")
	}
	return nil
}

func (s *Service) card(ctx context.Context, q rowQuery, item participant) (CampaignCard, error) {
	areas, err := s.areas(ctx, q)
	if err != nil {
		return CampaignCard{}, err
	}
	card := CampaignCard{
		ID: item.CampaignID, PublicRef: item.PublicRef, CompanyName: item.CompanyName,
		Initials: initials(item.CompanyName), HasLogo: item.LogoID != "", Greeting: item.Greeting,
		Headline: "A gift from " + item.CompanyName, Occasion: item.Occasion,
		Inclusion: InclusionMessage, DeliveryMode: item.DeliveryMode, AreasLabel: AreasSentence(areas),
		ArrivalLabel: arrivalLabel(item), ReviewWarning: ReviewWarning,
	}
	if item.Deadline != nil {
		card.ChooseBy = ChooseByLabel(*item.Deadline)
		card.Deadline = item.Deadline.UTC().Format(time.RFC3339)
		card.Instruction = "Pick one gift. Choose by " + card.ChooseBy + "."
	}
	var orderID, reference, productName, orderStatus string
	var needs bool
	var committed *time.Time
	err = q.QueryRow(ctx, `
		SELECT go.id::text, go.reference, gs.product_name, go.status, gs.needs_reselection, go.committed_at
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		WHERE go.funded_participation_id=$1::uuid
	`, item.FundedID).Scan(&orderID, &reference, &productName, &orderStatus, &needs, &committed)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return CampaignCard{}, err
	}
	if err == nil {
		card.OrderID = orderID
		card.OrderReference = reference
		card.CanTrack = true
		card.ReselectionRequired = needs && committed == nil
		if card.ReselectionRequired {
			card.PreviousGift = productName
		}
	}
	card.Status, card.StatusLabel, card.Action, card.ActionLabel, card.CanChoose = actionFor(item, card, s.nowUTC())
	if item.DeliveryMode == "office" && item.OfficeID != "" {
		office, err := s.office(ctx, q, item.OfficeID, item.CompanyID)
		if err == nil {
			card.Office = &office
		}
	}
	if item.DeliveryMode == "individual" {
		card.Prefill = &Address{Name: item.RecipientName, Phone: item.Phone, Line1: item.Line1, Line2: item.Line2, City: item.City, State: item.StateName, PIN: item.PIN}
		card.DigitalNote = DigitalNote
	}
	return card, nil
}

func actionFor(item participant, card CampaignCard, now time.Time) (status, label, action, actionLabel string, canChoose bool) {
	open := item.CampaignStatus == "live" && item.Deadline != nil && now.Before(*item.Deadline)
	switch {
	case card.ReselectionRequired && open:
		return "reselection", "Re-selection required", "reselect", "Choose a replacement", false
	case card.ReselectionRequired:
		return "closed", "Selection closed", "help", "Get help", false
	case item.State == "selected" && card.CanTrack:
		return "confirmed", "Gift confirmed", "track", "View order", false
	case item.State == "funded" && open:
		return "choose", "Choose your gift", "choose", "Choose your gift", true
	case card.CanTrack:
		return "closed", "Selection closed", "track", "View order", false
	default:
		return "closed", "Selection closed", "help", "Get help", false
	}
}

func (s *Service) gifts(ctx context.Context, q rowQuery, item participant) ([]Gift, error) {
	rows, err := q.Query(ctx, `
		SELECT p.id::text, p.name, p.description, COALESCE(c.name, ''), p.bundle_contents, p.in_stock, p.fulfilment
		FROM quotation_products qp
		JOIN products p ON p.id = qp.product_id
		LEFT JOIN catalogue_categories c ON c.id = p.category_id
		WHERE qp.quotation_id=$1::uuid AND qp.campaign_price_paise=$2 AND p.active
		ORDER BY p.name
	`, item.QuoteID, item.Entitlement)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var gifts []Gift
	for rows.Next() {
		var gift Gift
		if err := rows.Scan(&gift.ID, &gift.Name, &gift.Description, &gift.Category, &gift.Bundle, &gift.InStock, &gift.Fulfilment); err != nil {
			return nil, err
		}
		if gift.Bundle == nil {
			gift.Bundle = []string{}
		}
		gift.ImageIDs = []string{}
		gift.Variants = []Variant{}
		gifts = append(gifts, gift)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if gifts == nil {
		return []Gift{}, nil
	}
	for i := range gifts {
		images, err := q.Query(ctx, `SELECT id::text FROM product_images WHERE product_id=$1::uuid ORDER BY sort_order, created_at`, gifts[i].ID)
		if err != nil {
			return nil, err
		}
		for images.Next() {
			var id string
			if err := images.Scan(&id); err != nil {
				images.Close()
				return nil, err
			}
			gifts[i].ImageIDs = append(gifts[i].ImageIDs, id)
		}
		images.Close()
		variants, err := q.Query(ctx, `SELECT id::text, option_name, option_value FROM product_variants WHERE product_id=$1::uuid ORDER BY option_name, option_value`, gifts[i].ID)
		if err != nil {
			return nil, err
		}
		for variants.Next() {
			var variant Variant
			if err := variants.Scan(&variant.ID, &variant.Name, &variant.Value); err != nil {
				variants.Close()
				return nil, err
			}
			variant.Available = gifts[i].InStock
			gifts[i].Variants = append(gifts[i].Variants, variant)
		}
		variants.Close()
	}
	return gifts, nil
}

func hasStock(gifts []Gift, except string) bool {
	for _, gift := range gifts {
		if gift.ID != except && gift.InStock {
			return true
		}
	}
	return false
}

func (s *Service) lockGift(ctx context.Context, tx pgx.Tx, item participant, productID, variantID string) (Gift, string, string, error) {
	var gift Gift
	err := tx.QueryRow(ctx, `
		SELECT p.id::text, COALESCE(qp.name, p.name), p.description, p.bundle_contents, p.in_stock, p.active, p.fulfilment
		FROM products p
		JOIN quotation_products qp ON qp.product_id = p.id AND qp.quotation_id=$2::uuid AND qp.campaign_price_paise=$3
		WHERE p.id=$1::uuid
		FOR UPDATE OF p
	`, productID, item.QuoteID, item.Entitlement).Scan(&gift.ID, &gift.Name, &gift.Description, &gift.Bundle, &gift.InStock, new(bool), &gift.Fulfilment)
	if errors.Is(err, pgx.ErrNoRows) {
		return Gift{}, "", "", fail(http.StatusUnprocessableEntity, "invalid_selection", "This gift is not in your collection.")
	}
	if err != nil {
		return Gift{}, "", "", err
	}
	var active bool
	if err := tx.QueryRow(ctx, `SELECT active FROM products WHERE id=$1::uuid`, productID).Scan(&active); err != nil {
		return Gift{}, "", "", err
	}
	if !active || !gift.InStock {
		return Gift{}, "", "", fail(http.StatusConflict, "out_of_stock", "This gift is not available.")
	}
	if gift.Bundle == nil {
		gift.Bundle = []string{}
	}
	var count int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM product_variants WHERE product_id=$1::uuid`, productID).Scan(&count); err != nil {
		return Gift{}, "", "", err
	}
	label := ""
	chosen := ""
	if count > 0 {
		err := tx.QueryRow(ctx, `
			SELECT id::text, option_name || ': ' || option_value FROM product_variants WHERE id=$1::uuid AND product_id=$2::uuid
		`, variantID, productID).Scan(&chosen, &label)
		if errors.Is(err, pgx.ErrNoRows) || strings.TrimSpace(variantID) == "" {
			return Gift{}, "", "", fail(http.StatusUnprocessableEntity, "invalid_variant", "Choose an available option.")
		}
		if err != nil {
			return Gift{}, "", "", err
		}
	} else if strings.TrimSpace(variantID) != "" {
		return Gift{}, "", "", fail(http.StatusUnprocessableEntity, "invalid_variant", "This gift has no options.")
	}
	images, err := tx.Query(ctx, `SELECT id::text FROM product_images WHERE product_id=$1::uuid ORDER BY sort_order`, productID)
	if err != nil {
		return Gift{}, "", "", err
	}
	defer images.Close()
	gift.ImageIDs = []string{}
	for images.Next() {
		var id string
		if err := images.Scan(&id); err != nil {
			return Gift{}, "", "", err
		}
		gift.ImageIDs = append(gift.ImageIDs, id)
	}
	return gift, chosen, label, images.Err()
}

func (s *Service) delivery(ctx context.Context, tx pgx.Tx, item participant, gift Gift, in ConfirmInput) (string, error) {
	if gift.Fulfilment == "digital" {
		return "digital", nil
	}
	switch item.DeliveryMode {
	case "office":
		if strings.TrimSpace(in.OfficeID) != "" && in.OfficeID != item.OfficeID {
			return "", fail(http.StatusUnprocessableEntity, "foreign_office", "The company office cannot be changed.")
		}
		office, err := s.office(ctx, tx, item.OfficeID, item.CompanyID)
		if err != nil {
			_ = s.exception(ctx, tx, item.CompanyID, item.CampaignID, "office_unavailable", "Office delivery is not available for a new confirmation.")
			return "", fail(http.StatusConflict, "office_unavailable", "Office delivery needs Varyaa to review the saved office.")
		}
		ok, err := s.pinAllowed(ctx, tx, office.PIN)
		if err != nil || !ok {
			_ = s.exception(ctx, tx, item.CompanyID, item.CampaignID, "office_unavailable", "The saved office PIN is outside the configured area.")
			return "", fail(http.StatusConflict, "office_unavailable", "Office delivery needs Varyaa to review the saved office.")
		}
		return "office", nil
	case "individual":
		if err := cleanAddress(&in.Delivery); err != nil {
			return "", err
		}
		ok, err := s.pinAllowed(ctx, tx, in.Delivery.PIN)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", invalid(map[string]string{"pin": InvalidPINMessage})
		}
		return "individual", nil
	default:
		return "", fail(http.StatusConflict, "selection_closed", "This delivery arrangement cannot be confirmed.")
	}
}

func (s *Service) recordDelivery(ctx context.Context, tx pgx.Tx, item participant, selectionID, orderID, mode string, in ConfirmInput) error {
	switch mode {
	case "digital":
		return nil
	case "office":
		office, err := s.office(ctx, tx, item.OfficeID, item.CompanyID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO office_delivery_snapshots (selection_id, office_id, label, line1, line2, city, state, pin, contact_name, contact_phone)
			SELECT $1::uuid, id, label, line1, line2, city, state, pin, contact_name, contact_phone
			FROM company_offices WHERE id=$2::uuid AND company_id=$3::uuid AND active
		`, selectionID, item.OfficeID, item.CompanyID)
		_ = office
		return err
	case "individual":
		_, err := tx.Exec(ctx, `
			INSERT INTO private_deliveries (
			  selection_id, order_id, company_id, recipient_id, recipient_name, phone, alternate_phone,
			  line1, line2, landmark, city, state, pin
			) VALUES ($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		`, selectionID, orderID, item.CompanyID, item.RecipientID, in.Delivery.Name, in.Delivery.Phone, in.Delivery.AlternatePhone,
			in.Delivery.Line1, in.Delivery.Line2, in.Delivery.Landmark, in.Delivery.City, in.Delivery.State, in.Delivery.PIN)
		return err
	default:
		return fail(http.StatusConflict, "selection_closed", "This delivery arrangement cannot be confirmed.")
	}
}

func (s *Service) insertSelection(ctx context.Context, tx pgx.Tx, item participant, gift Gift, variantID, variantLabel, mode string, version int, needs bool) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO gift_selections (
		  funded_participation_id, campaign_id, company_id, recipient_id, product_id, product_name,
		  variant_id, variant_label, bundle_contents, branding_ref, delivery_mode, status, needs_reselection, version, confirmed_at
		) VALUES (
		  $1::uuid, $2::uuid, $3::uuid, $4::uuid, $5::uuid, $6,
		  NULLIF($7, '')::uuid, $8, $9, $10, $11, 'active', $12, $13, $14
		) RETURNING id::text
	`, item.FundedID, item.CampaignID, item.CompanyID, item.RecipientID, gift.ID, gift.Name,
		variantID, variantLabel, gift.Bundle, item.LogoID, mode, needs, version, s.nowUTC()).Scan(&id)
	return id, err
}

func cleanAddress(in *Address) error {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = digits(in.Phone)
	in.AlternatePhone = digits(in.AlternatePhone)
	in.Line1 = strings.TrimSpace(in.Line1)
	in.Line2 = strings.TrimSpace(in.Line2)
	in.Landmark = strings.TrimSpace(in.Landmark)
	in.City = strings.TrimSpace(in.City)
	in.State = strings.TrimSpace(in.State)
	in.PIN = digits(in.PIN)
	fields := map[string]string{}
	if len(in.Name) < 1 || len(in.Name) > 120 {
		fields["name"] = "Enter the recipient name."
	}
	if len(in.Phone) < 8 || len(in.Phone) > 15 {
		fields["phone"] = "Enter a contact number."
	}
	if in.AlternatePhone != "" && (len(in.AlternatePhone) < 8 || len(in.AlternatePhone) > 15) {
		fields["alternatePhone"] = "Enter a valid alternate number or leave it blank."
	}
	if len(in.Line1) < 1 || len(in.Line1) > 120 {
		fields["line1"] = "Enter the address."
	}
	if len(in.City) < 1 || len(in.State) < 1 {
		fields["city"] = "Enter the city and state."
	}
	if len(in.PIN) != 6 {
		fields["pin"] = InvalidPINMessage
	}
	if len(fields) > 0 {
		return invalid(fields)
	}
	return nil
}

func digits(value string) string {
	var b strings.Builder
	for _, r := range value {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *Service) pinAllowed(ctx context.Context, q rowQuery, pin string) (bool, error) {
	var count int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM service_pins WHERE active`).Scan(&count); err != nil {
		return false, err
	}
	if count == 0 {
		return false, nil
	}
	var active bool
	err := q.QueryRow(ctx, `SELECT active FROM service_pins WHERE pin=$1`, digits(pin)).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}

func (s *Service) areas(ctx context.Context, q rowQuery) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT locality FROM service_pins WHERE active ORDER BY locality`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var locality string
		if err := rows.Scan(&locality); err != nil {
			return nil, err
		}
		out = append(out, locality)
	}
	return out, rows.Err()
}

func (s *Service) office(ctx context.Context, q rowQuery, officeID, companyID string) (OfficeView, error) {
	var office OfficeView
	err := q.QueryRow(ctx, `
		SELECT label, line1, line2, city, state, pin
		FROM company_offices
		WHERE id=$1::uuid AND company_id=$2::uuid AND active
	`, officeID, companyID).Scan(&office.Label, &office.Line1, &office.Line2, &office.City, &office.State, &office.PIN)
	if errors.Is(err, pgx.ErrNoRows) {
		return OfficeView{}, platform.ErrNotFound
	}
	office.Note = OfficeSlip
	return office, err
}

type orderRow struct {
	ID string
}

func (s *Service) lockOrder(ctx context.Context, tx pgx.Tx, fundedID string) (orderRow, bool, error) {
	var row orderRow
	err := tx.QueryRow(ctx, `SELECT id::text FROM gift_orders WHERE funded_participation_id=$1::uuid FOR UPDATE`, fundedID).Scan(&row.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return orderRow{}, false, nil
	}
	return row, err == nil, err
}

func (s *Service) replay(ctx context.Context, tx pgx.Tx, item participant, existing orderRow, in ConfirmInput, view *OrderView) error {
	var productID, storedVariant, key string
	err := tx.QueryRow(ctx, `
		SELECT gs.product_id::text, COALESCE(gs.variant_id::text, ''), go.idempotency_key
		FROM gift_orders go JOIN gift_selections gs ON gs.id = go.selection_id
		WHERE go.id=$1::uuid
	`, existing.ID).Scan(&productID, &storedVariant, &key)
	if err != nil {
		return err
	}
	sameProduct := productID == in.ProductID && (strings.TrimSpace(in.VariantID) == "" || in.VariantID == storedVariant)
	same := sameProduct || (in.IdempotencyKey != "" && in.IdempotencyKey == key)
	if !same {
		return fail(http.StatusConflict, "selection_conflict", "A different gift is already confirmed for this entitlement.")
	}
	loaded, err := s.orderByID(ctx, tx, "", existing.ID)
	if err != nil {
		return err
	}
	loaded.Repeated = true
	*view = loaded
	_ = item
	return nil
}

func (s *Service) orderByID(ctx context.Context, q rowQuery, email, orderID string) (OrderView, error) {
	var view OrderView
	var bundle []string
	var selected time.Time
	var mode, company, recipient, selectionID string
	var delivered *time.Time
	err := q.QueryRow(ctx, `
		SELECT go.id::text, go.reference, go.campaign_id::text, co.display_name, gs.product_name, gs.variant_label,
		  gs.bundle_contents, gs.delivery_mode, go.delivery_window, go.status, go.delivered_at, gs.confirmed_at, go.company_id::text,
		  go.recipient_id::text, gs.id::text, gs.needs_reselection,
		  EXISTS (SELECT 1 FROM thank_you_acknowledgements t WHERE t.campaign_id = go.campaign_id AND t.recipient_id = go.recipient_id)
		FROM gift_orders go
		JOIN gift_selections gs ON gs.id = go.selection_id
		JOIN companies co ON co.id = go.company_id
		WHERE go.id=$1::uuid
	`, orderID).Scan(&view.ID, &view.Reference, &view.CampaignID, &view.CompanyName, &view.ProductName, &view.VariantLabel,
		&bundle, &mode, &view.DeliveryWindow, &view.Status, &delivered, &selected, &company, &recipient, &selectionID, &view.Reselection, &view.ThankYouSent)
	if errors.Is(err, pgx.ErrNoRows) {
		return OrderView{}, platform.ErrNotFound
	}
	if err != nil {
		return OrderView{}, err
	}
	if email != "" {
		var owns bool
		err = q.QueryRow(ctx, `
			SELECT EXISTS (
			  SELECT 1 FROM gift_orders go
			  JOIN recipients r ON r.id = go.recipient_id
			  LEFT JOIN campaign_contacts cc ON cc.campaign_id = go.campaign_id AND cc.recipient_id = go.recipient_id
			  WHERE go.id=$1::uuid AND lower(COALESCE(cc.email, r.email_normalized)) = $2
			    AND (cc.recipient_id IS NULL OR cc.email_verified_at IS NOT NULL)
			)
		`, orderID, strings.ToLower(strings.TrimSpace(email))).Scan(&owns)
		if err != nil {
			return OrderView{}, err
		}
		if !owns {
			return OrderView{}, platform.ErrNotFound
		}
	}
	if bundle == nil {
		bundle = []string{}
	}
	view.Bundle = bundle
	view.DeliveryMode = mode
	view.StatusLabel = StatusLabel(view.Status)
	if delivered != nil {
		view.DeliveredAt = delivered.UTC().Format(time.RFC3339)
	}
	view.SelectedAt = selected.UTC().Format(time.RFC3339)
	view.ThankYouReady = true
	view.ImageIDs = []string{}
	view.History = []HistoryEntry{}
	images, err := q.Query(ctx, `
		SELECT i.id::text FROM product_images i
		JOIN gift_selections gs ON gs.product_id = i.product_id
		WHERE gs.id=$1::uuid ORDER BY i.sort_order
	`, selectionID)
	if err != nil {
		return OrderView{}, err
	}
	for images.Next() {
		var id string
		if err := images.Scan(&id); err != nil {
			images.Close()
			return OrderView{}, err
		}
		view.ImageIDs = append(view.ImageIDs, id)
	}
	images.Close()
	history, err := q.Query(ctx, `SELECT status, created_at FROM gift_order_status_history WHERE order_id=$1::uuid ORDER BY created_at, id`, orderID)
	if err != nil {
		return OrderView{}, err
	}
	for history.Next() {
		var entry HistoryEntry
		var at time.Time
		if err := history.Scan(&entry.Status, &at); err != nil {
			history.Close()
			return OrderView{}, err
		}
		entry.Label = StatusLabel(entry.Status)
		entry.CreatedAt = at.UTC().Format(time.RFC3339)
		view.History = append(view.History, entry)
	}
	history.Close()
	if mode == "individual" {
		var address Address
		err = q.QueryRow(ctx, `
			SELECT recipient_name, phone, alternate_phone, line1, line2, landmark, city, state, pin
			FROM private_deliveries WHERE selection_id=$1::uuid
		`, selectionID).Scan(&address.Name, &address.Phone, &address.AlternatePhone, &address.Line1, &address.Line2, &address.Landmark, &address.City, &address.State, &address.PIN)
		if err == nil {
			view.Address = &address
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return OrderView{}, err
		}
	}
	if mode == "office" {
		var office OfficeView
		err = q.QueryRow(ctx, `
			SELECT label, line1, line2, city, state, pin FROM office_delivery_snapshots WHERE selection_id=$1::uuid
		`, selectionID).Scan(&office.Label, &office.Line1, &office.Line2, &office.City, &office.State, &office.PIN)
		if err == nil {
			office.Note = OfficeSlip
			view.Office = &office
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return OrderView{}, err
		}
	}
	_ = company
	_ = recipient
	return view, nil
}

func (s *Service) nextReference(ctx context.Context, tx pgx.Tx) (string, error) {
	year := platform.Business(s.nowUTC()).Year()
	var n int
	err := tx.QueryRow(ctx, `
		INSERT INTO order_reference_counters (business_year, last_number) VALUES ($1, 1)
		ON CONFLICT (business_year) DO UPDATE SET last_number = order_reference_counters.last_number + 1
		RETURNING last_number
	`, year).Scan(&n)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("ORD-%d-%03d", year, n), nil
}

func arrivalLabel(item participant) string {
	if item.ArrivalFrom == nil || item.ArrivalTo == nil {
		return "Expected delivery window to be confirmed"
	}
	return item.ArrivalFrom.Format("2 Jan 2006") + " to " + item.ArrivalTo.Format("2 Jan 2006")
}

func initials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "V"
	}
	first := []rune(parts[0])
	if len(parts) == 1 {
		if len(first) > 1 {
			return strings.ToUpper(string(first[:1]))
		}
		return strings.ToUpper(string(first))
	}
	second := []rune(parts[1])
	return strings.ToUpper(string([]rune{first[0], second[0]}))
}

func (s *Service) audit(ctx context.Context, tx rowQuery, actor, companyID, action, entityType, entityID string, metadata map[string]any) error {
	raw, err := json.Marshal(platform.Metadata(metadata))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, $3, $4, $5, 'selection', $6::jsonb)
	`, actor, companyID, action, entityType, entityID, raw)
	return err
}

func (s *Service) alert(ctx context.Context, tx rowQuery, eventType, entityType, entityID, summary, companyID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ($1, $2, $3, $4, '/internal/admin/participation', NULLIF($5, '')::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, eventType, entityType, entityID, summary, companyID)
	return err
}

func (s *Service) exception(ctx context.Context, tx rowQuery, companyID, campaignID, kind, notes string) error {
	if campaignID == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO operational_exceptions (company_id, campaign_id, kind, notes)
		VALUES ($1::uuid, $2::uuid, $3, $4)
		ON CONFLICT (campaign_id, kind) WHERE status = 'open' AND campaign_id IS NOT NULL DO NOTHING
	`, companyID, campaignID, kind, notes)
	return err
}

func (s *Service) escalate(ctx context.Context, item participant, notes string) error {
	return s.tx(ctx, func(tx pgx.Tx) error {
		var selectionID, campaignID string
		err := tx.QueryRow(ctx, `
			SELECT gs.id::text, gs.campaign_id::text FROM gift_selections gs
			WHERE gs.funded_participation_id=$1::uuid AND gs.status='active' AND gs.needs_reselection
		`, item.FundedID).Scan(&selectionID, &campaignID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.markEscalated(ctx, tx, selectionID); err != nil {
			return err
		}
		return s.exception(ctx, tx, item.CompanyID, campaignID, "replacement_unavailable", notes)
	})
}

func (s *Service) markEscalated(ctx context.Context, tx rowQuery, selectionID string) error {
	_, err := tx.Exec(ctx, `
		UPDATE stock_exceptions SET status='escalated'
		WHERE selection_id=$1::uuid AND status='open'
	`, selectionID)
	if err != nil {
		return err
	}
	return s.alert(ctx, tx, "selection.escalated", "gift_selection", selectionID, "A gift replacement needs manual review.", "")
}
