package payment

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/platform"
)

type quoteRow struct {
	ID             string
	CampaignID     string
	CompanyID      string
	Version        int
	Lifecycle      string
	Currency       string
	Total          int64
	Expires        time.Time
	Reference      string
	CampaignRef    string
	CampaignName   string
	RecipientCount int
	DeliveryMode   string
	Email          string
	Phone          string
	Purpose        string
}

type operationRow struct {
	ID            string
	Status        string
	ProviderOrder string
	Amount        int64
	Currency      string
	Purpose       string
	Version       int
	Hash          string
	CheckoutSeen  *time.Time
	Provider      string
}

func (s *Service) CreateForCompany(ctx context.Context, userID, companyID, campaignID, quoteID, idemKey string) (Checkout, error) {
	if err := s.role(ctx, s.pool, userID, companyID, true); err != nil {
		return Checkout{}, err
	}
	return s.create(ctx, companyID, campaignID, quoteID, "user:"+userID, idemKey)
}

func (s *Service) CreateForFinance(ctx context.Context, token string) (Checkout, error) {
	companyID, quoteID, campaignID, err := s.financeScope(ctx, token)
	if err != nil {
		return Checkout{}, err
	}
	sum := sha256.Sum256([]byte(token))
	return s.create(ctx, companyID, campaignID, quoteID, "finance:"+hexEncode(sum[:8]), "")
}

func (s *Service) create(ctx context.Context, companyID, campaignID, quoteID, actor, idemKey string) (Checkout, error) {
	if s.provider == nil {
		return Checkout{}, fail(http.StatusServiceUnavailable, "payment_configuration_required", "Payment is not configured.")
	}
	var reserved operationRow
	var quote quoteRow
	err := s.tx(ctx, func(tx pgx.Tx) error {
		var err error
		status, deadline, err := lockCampaign(ctx, tx, companyID, campaignID)
		if err != nil {
			return err
		}
		quote, err = lockQuote(ctx, tx, companyID, quoteID)
		if err != nil {
			return err
		}
		if quote.CampaignID != campaignID {
			return platform.ErrNotFound
		}
		if err := payable(quote, s.now().UTC()); err != nil {
			return err
		}
		purpose := quote.Purpose
		if purpose == "" {
			purpose = "initial"
		}
		switch purpose {
		case "initial":
			if status != "awaiting_payment" {
				return fail(http.StatusConflict, "conflict", "This campaign is not awaiting payment.")
			}
		case "incremental":
			if status == "cancelled" {
				return fail(http.StatusConflict, "payment_after_cancellation", "This campaign has been cancelled.")
			}
			if status != "live" || deadline == nil || !s.now().UTC().Before(*deadline) {
				return fail(http.StatusConflict, "payment_after_deadline", "Additional funding is not available after the selection deadline.")
			}
		default:
			return fail(http.StatusConflict, "quotation_inactive", "This quotation cannot be paid.")
		}
		existing, err := openOperation(ctx, tx, quote.ID)
		if err != nil {
			return err
		}
		if existing.ID != "" {
			if existing.ProviderOrder != "" && existing.Status == "pending" {
				reserved = existing
				return nil
			}
			return fail(http.StatusConflict, "payment_in_flight", "A payment may be in progress. Refresh the payment status before trying again.")
		}
		hash := fingerprint(quote.ID, quote.Version, quote.Total, purpose)
		if idemKey != "" {
			var prior operationRow
			var priorQuote string
			err := tx.QueryRow(ctx, `
				SELECT id::text, status, COALESCE(provider_order_id, ''), COALESCE(amount_paise, 0), currency, purpose,
				  COALESCE(quotation_version, 0), COALESCE(request_hash, ''), checkout_acknowledged_at, quotation_id::text
				FROM payment_operations
				WHERE company_id=$1::uuid AND idempotency_actor=$2 AND idempotency_key=$3
			`, companyID, actor, idemKey).Scan(&prior.ID, &prior.Status, &prior.ProviderOrder, &prior.Amount, &prior.Currency, &prior.Purpose, &prior.Version, &prior.Hash, &prior.CheckoutSeen, &priorQuote)
			if err == nil {
				if priorQuote != quote.ID || prior.Hash != hash {
					return fail(http.StatusConflict, "idempotency_conflict", "This payment key was already used for a different quotation.")
				}
				reserved = prior
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO payment_operations (
			  quotation_id, company_id, campaign_id, status, purpose, quotation_version, provider, amount_paise, currency,
			  idempotency_actor, idempotency_key, request_hash
			) VALUES (
			  $1::uuid, $2::uuid, $3::uuid, 'reserving', $4, $5, $6, $7, 'INR', $8, NULLIF($9, ''), $10
			) RETURNING id::text
		`, quote.ID, companyID, campaignID, purpose, quote.Version, s.provider.Name(), quote.Total, actor, idemKey, hash).Scan(&id)
		if uniqueViolation(err) {
			return fail(http.StatusConflict, "payment_in_flight", "A payment may be in progress. Refresh the payment status before trying again.")
		}
		if err != nil {
			return err
		}
		reserved = operationRow{ID: id, Status: "reserving", Amount: quote.Total, Currency: "INR", Purpose: purpose, Version: quote.Version, Hash: hash}
		return nil
	})
	if err != nil {
		return Checkout{}, err
	}
	if reserved.ProviderOrder != "" {
		return s.checkout(quote, reserved), nil
	}
	receipt := strings.ReplaceAll(reserved.ID, "-", "")
	if len(receipt) > 40 {
		receipt = receipt[:40]
	}
	created, err := s.provider.CreateOrder(ctx, OrderRequest{
		AttemptID: reserved.ID, AmountPaise: quote.Total, Currency: "INR", Receipt: receipt,
		Notes: map[string]string{
			"quotation_id": quote.ID, "quotation_version": itoa(quote.Version),
			"purpose": reserved.Purpose, "campaign_id": quote.CampaignID,
		},
	})
	if err != nil {
		status := "failed"
		if errors.Is(err, ErrAmbiguous) {
			status = "uncertain"
		}
		_, _ = s.pool.Exec(ctx, `UPDATE payment_operations SET status=$2, uncertain=$3, updated_at=$4 WHERE id=$1::uuid AND status='reserving'`, reserved.ID, status, status == "uncertain", s.now().UTC())
		if errors.Is(err, ErrAmbiguous) {
			return Checkout{}, fail(http.StatusServiceUnavailable, "payment_uncertain", "The payment provider did not confirm whether an order was created. Refresh before trying again.")
		}
		return Checkout{}, fail(http.StatusBadGateway, "provider_rejected", "The payment provider rejected the order. You can try again.")
	}
	if created.AmountPaise != quote.Total || created.Currency != "INR" || created.ProviderOrderID == "" {
		_, _ = s.pool.Exec(ctx, `UPDATE payment_operations SET status='uncertain', uncertain=true, updated_at=$2 WHERE id=$1::uuid`, reserved.ID, s.now().UTC())
		return Checkout{}, fail(http.StatusServiceUnavailable, "payment_uncertain", "The payment provider returned an unexpected order. Refresh before trying again.")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE payment_operations
		SET status='pending', provider_order_id=$2, provider_status='created', uncertain=false, updated_at=$3
		WHERE id=$1::uuid AND status='reserving'
	`, reserved.ID, created.ProviderOrderID, s.now().UTC())
	if err != nil || tag.RowsAffected() != 1 {
		return Checkout{}, fail(http.StatusServiceUnavailable, "payment_uncertain", "The payment order could not be stored. Refresh before trying again.")
	}
	reserved.ProviderOrder = created.ProviderOrderID
	reserved.Status = "pending"
	return s.checkout(quote, reserved), nil
}

func (s *Service) checkout(quote quoteRow, op operationRow) Checkout {
	return Checkout{
		PaymentOperationID: op.ID, ProviderOrderID: op.ProviderOrder, AmountPaise: quote.Total, Currency: "INR",
		KeyID: s.provider.PublicKey(), Provider: s.provider.Name(), Mode: s.Mode(),
		Prefill: Prefill{Email: quote.Email, Contact: quote.Phone}, Status: "pending",
	}
}

func payable(quote quoteRow, now time.Time) error {
	if quote.Currency != "INR" {
		return fail(http.StatusConflict, "quotation_inactive", "This quotation cannot be paid.")
	}
	if quote.Lifecycle != "issued" || !now.Before(quote.Expires) {
		return fail(http.StatusConflict, "quotation_inactive", "This quotation is no longer payable.")
	}
	return nil
}

func lockQuote(ctx context.Context, tx pgx.Tx, companyID, quoteID string) (quoteRow, error) {
	var quote quoteRow
	var billing []byte
	err := tx.QueryRow(ctx, `
		SELECT id::text, campaign_id::text, company_id::text, version, lifecycle_status, currency, total_paise, expires_at,
		  reference, campaign_ref, campaign_name, recipient_count, delivery_mode, purpose, billing
		FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE
	`, quoteID, companyID).Scan(
		&quote.ID, &quote.CampaignID, &quote.CompanyID, &quote.Version, &quote.Lifecycle, &quote.Currency, &quote.Total, &quote.Expires,
		&quote.Reference, &quote.CampaignRef, &quote.CampaignName, &quote.RecipientCount, &quote.DeliveryMode, &quote.Purpose, &billing,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return quoteRow{}, platform.ErrNotFound
	}
	if err != nil {
		return quoteRow{}, err
	}
	var bill struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
	}
	_ = json.Unmarshal(billing, &bill)
	quote.Email = strings.TrimSpace(bill.Email)
	quote.Phone = strings.TrimSpace(bill.Phone)
	return quote, nil
}

func lockCampaign(ctx context.Context, tx pgx.Tx, companyID, campaignID string) (string, *time.Time, error) {
	var status string
	var deadline *time.Time
	err := tx.QueryRow(ctx, `SELECT status, selection_deadline FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, campaignID, companyID).Scan(&status, &deadline)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, platform.ErrNotFound
	}
	if err != nil {
		return "", nil, err
	}
	return status, deadline, nil
}

func openOperation(ctx context.Context, q rowQuery, quoteID string) (operationRow, error) {
	var op operationRow
	err := q.QueryRow(ctx, `
		SELECT id::text, status, COALESCE(provider_order_id, ''), COALESCE(amount_paise, 0), currency, purpose,
		  COALESCE(quotation_version, 0), COALESCE(request_hash, ''), checkout_acknowledged_at, provider
		FROM payment_operations
		WHERE quotation_id=$1::uuid AND status IN ('reserving', 'pending', 'uncertain')
		ORDER BY created_at DESC LIMIT 1
	`, quoteID).Scan(&op.ID, &op.Status, &op.ProviderOrder, &op.Amount, &op.Currency, &op.Purpose, &op.Version, &op.Hash, &op.CheckoutSeen, &op.Provider)
	if errors.Is(err, pgx.ErrNoRows) {
		return operationRow{}, nil
	}
	return op, err
}

// AcknowledgeCheckout verifies a browser signature and leaves the campaign unpaid.
func (s *Service) AcknowledgeCheckout(ctx context.Context, companyID, campaignID, orderID, paymentID, signature string) (Status, error) {
	if orderID == "" || paymentID == "" || signature == "" {
		return Status{}, fail(http.StatusUnprocessableEntity, "validation_failed", "The checkout response is incomplete.")
	}
	var storedOrder, quoteID string
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(provider_order_id, ''), quotation_id::text
		FROM payment_operations
		WHERE company_id=$1::uuid AND campaign_id=$2::uuid AND provider_order_id=$3 AND status IN ('pending', 'uncertain', 'captured')
		ORDER BY created_at DESC LIMIT 1
	`, companyID, campaignID, orderID).Scan(&storedOrder, &quoteID)
	if errors.Is(err, pgx.ErrNoRows) || storedOrder == "" || storedOrder != orderID {
		return Status{}, fail(http.StatusConflict, "unexpected_order", "This checkout response does not match the server order.")
	}
	if err != nil {
		return Status{}, err
	}
	if err := s.provider.VerifyCheckout(storedOrder, paymentID, signature); err != nil {
		return Status{}, fail(http.StatusBadRequest, "invalid_signature", "The checkout response could not be verified.")
	}
	now := s.now().UTC()
	_, err = s.pool.Exec(ctx, `
		UPDATE payment_operations SET checkout_acknowledged_at=COALESCE(checkout_acknowledged_at, $1), updated_at=$1
		WHERE provider=$2 AND provider_order_id=$3 AND status='pending'
	`, now, s.provider.Name(), storedOrder)
	if err != nil {
		return Status{}, err
	}
	return s.statusForQuote(ctx, companyID, quoteID)
}

// ReconcileBeforeEdit asks the provider before an unpaid edit proceeds.
func (s *Service) ReconcileBeforeEdit(ctx context.Context, companyID, quoteID string) error {
	var campaignID, orderID, status, providerName string
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(campaign_id::text, ''), COALESCE(provider_order_id, ''), status, provider
		FROM payment_operations
		WHERE quotation_id=$1::uuid AND company_id=$2::uuid AND status IN ('reserving', 'pending', 'uncertain', 'captured', 'review')
		ORDER BY created_at DESC LIMIT 1
	`, quoteID, companyID).Scan(&campaignID, &orderID, &status, &providerName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status == "captured" || status == "review" {
		return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
	}
	if orderID == "" || providerName == "unassigned" || status == "uncertain" || status == "reserving" {
		return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
	}
	payments, err := s.provider.OrderPayments(ctx, orderID)
	if err != nil {
		return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
	}
	for _, payment := range payments {
		if payment.Captured || payment.Status == "captured" {
			return gate("payment_recorded", "A payment was recorded for this quotation.")
		}
		if payment.Status == "authorized" {
			return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
		}
	}
	order, err := s.provider.Order(ctx, orderID)
	if err != nil || order.Status == "paid" {
		return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE payment_operations SET status='abandoned', provider_status=$2, updated_at=$3
		WHERE quotation_id=$1::uuid AND provider_order_id=$4 AND status='pending'
	`, quoteID, order.Status, s.now().UTC(), orderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return gate("payment_in_flight", "A payment may be in progress. This campaign cannot be edited until it is reconciled.")
	}
	return nil
}

func (s *Service) StatusForCompany(ctx context.Context, userID, companyID, campaignID string) (Status, error) {
	if err := s.role(ctx, s.pool, userID, companyID, false); err != nil {
		return Status{}, err
	}
	var quoteID string
	err := s.pool.QueryRow(ctx, `
		SELECT id::text FROM quotations
		WHERE company_id=$1::uuid AND campaign_id=$2::uuid
		ORDER BY version DESC LIMIT 1
	`, companyID, campaignID).Scan(&quoteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, platform.ErrNotFound
	}
	if err != nil {
		return Status{}, err
	}
	return s.statusForQuote(ctx, companyID, quoteID)
}

func (s *Service) StatusForFinance(ctx context.Context, token string) (Status, error) {
	companyID, quoteID, _, err := s.financeScope(ctx, token)
	if err != nil {
		return Status{}, err
	}
	return s.statusForQuote(ctx, companyID, quoteID)
}

func (s *Service) financeScope(ctx context.Context, token string) (string, string, string, error) {
	if len(token) < 40 {
		return "", "", "", fail(http.StatusNotFound, "finance_link_invalid", "This payment link is not valid.")
	}
	sum := sha256.Sum256([]byte(token))
	var companyID, quoteID, campaignID, lifecycle string
	var revoked *time.Time
	var expires time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT c.company_id::text, c.quotation_id::text, q.campaign_id::text, q.lifecycle_status, q.expires_at, c.revoked_at
		FROM finance_capabilities c JOIN quotations q ON q.id = c.quotation_id
		WHERE c.token_hash=$1
	`, sum[:]).Scan(&companyID, &quoteID, &campaignID, &lifecycle, &expires, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", "", fail(http.StatusNotFound, "finance_link_invalid", "This payment link is not valid.")
	}
	if err != nil {
		return "", "", "", err
	}
	if revoked != nil && lifecycle != "settled" {
		return "", "", "", fail(http.StatusConflict, "finance_link_invalid", "This payment link is no longer payable.")
	}
	if lifecycle != "issued" && lifecycle != "settled" {
		return "", "", "", fail(http.StatusConflict, "quotation_inactive", "This quotation is no longer payable.")
	}
	if lifecycle == "issued" && !s.now().UTC().Before(expires) {
		return "", "", "", fail(http.StatusConflict, "quotation_inactive", "This quotation has expired.")
	}
	return companyID, quoteID, campaignID, nil
}

func (s *Service) statusForQuote(ctx context.Context, companyID, quoteID string) (Status, error) {
	quote, err := s.readQuote(ctx, companyID, quoteID)
	if err != nil {
		return Status{}, err
	}
	var campaignStatus, policy, explicit string
	var paidAt *time.Time
	err = s.pool.QueryRow(ctx, `
		SELECT status, deadline_policy, COALESCE(explicit_deadline::text, ''), paid_at
		FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid
	`, quote.CampaignID, companyID).Scan(&campaignStatus, &policy, &explicit, &paidAt)
	if err != nil {
		return Status{}, err
	}
	var opStatus, orderID, paymentID string
	var seen *time.Time
	_ = s.pool.QueryRow(ctx, `
		SELECT o.status, COALESCE(o.provider_order_id, ''), COALESCE(c.provider_payment_id, ''), o.checkout_acknowledged_at
		FROM payment_operations o
		LEFT JOIN payment_captures c ON c.payment_operation_id = o.id AND c.effective
		WHERE o.quotation_id=$1::uuid
		ORDER BY CASE o.status WHEN 'captured' THEN 0 WHEN 'review' THEN 1 WHEN 'pending' THEN 2 WHEN 'uncertain' THEN 3 ELSE 4 END, o.created_at DESC
		LIMIT 1
	`, quoteID).Scan(&opStatus, &orderID, &paymentID, &seen)
	var review bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_exceptions WHERE quotation_id=$1::uuid AND status='open')`, quoteID).Scan(&review)
	incremental := quote.Purpose == "incremental"
	payableCampaign := (campaignStatus == "awaiting_payment" && !incremental) || (incremental && campaignStatus == "live")
	view := Status{
		CampaignStatus: campaignStatus, CampaignRef: quote.CampaignRef, CampaignName: quote.CampaignName,
		QuotationReference: quote.Reference, QuotationVersion: quote.Version, TotalPaise: quote.Total, Currency: "INR",
		RecipientCount: quote.RecipientCount, DeliveryMode: quote.DeliveryMode, ProviderOrderID: orderID, ProviderPaymentID: paymentID,
		Status:    "awaiting_payment",
		Retryable: quote.Lifecycle == "issued" && s.now().UTC().Before(quote.Expires) && payableCampaign,
		Message:   "Awaiting payment.", ManualReview: review,
	}
	open := opStatus == "pending" || opStatus == "uncertain" || opStatus == "reserving" || opStatus == "review"
	view.Payable = view.Retryable && !open
	view.Resume = view.Retryable && opStatus == "pending" && seen == nil && orderID != ""
	switch {
	case quote.Lifecycle == "settled" || opStatus == "captured" || (campaignStatus == "live" && !incremental):
		view.Status = "paid"
		view.Retryable = false
		view.Payable = false
		if incremental {
			view.Message = "Additional payment confirmed. The original payment and selection deadline are unchanged."
			view.InvitationNote = "Only the newly funded recipients can choose. Existing recipients are unchanged."
		} else if campaignStatus == "cancelled" {
			view.Message = "This campaign is cancelled. Captured payments remain on record and were not refunded automatically."
		} else {
			view.Message = "Payment confirmed. The campaign is live."
			view.InvitationNote = "Your recipients will receive their invitations from Varyaa within 24 hours."
			view.AuthenticityNote = "Tell your team a gift link from Varyaa is coming, so they know it's genuine."
			view.TeamMessage = "Hi team, we have a gift for you! You’ll receive a link from Varyaa within 24 hours. It’s genuine, so please open it and choose your gift."
		}
		if paidAt != nil {
			view.PaidAt = paidAt.UTC().Format(time.RFC3339)
			var explicitTime *time.Time
			if policy == "explicit" && explicit != "" {
				if parsed, ok := campaign.ParseDate(explicit); ok {
					explicitTime = &parsed
				}
			}
			projected := campaign.Project(*paidAt, explicitTime, nil, false)
			view.SelectionDeadline = projected.DeadlineExclusive
			view.SelectionLabel = projected.SelectionUntilLabel
			view.ArrivalLabel = projected.ArrivalLabel
		}
	case review || opStatus == "review":
		view.Status = "review"
		view.Retryable = false
		view.Payable = false
		view.ManualReview = true
		view.Message = "This payment needs Varyaa to review it before the campaign can continue."
	case opStatus == "uncertain" || opStatus == "reserving":
		view.Status = "pending_confirmation"
		view.Retryable = false
		view.Payable = false
		view.Message = "Payment is not confirmed yet. Refresh the status before trying again."
	case opStatus == "pending" && seen != nil:
		view.Status = "pending_confirmation"
		view.Retryable = false
		view.Payable = false
		view.Message = "Payment is waiting for confirmation. This screen will update when the provider confirms it."
	case opStatus == "pending":
		view.Status = "pending_confirmation"
		view.Retryable = false
		view.Payable = false
		view.Message = "A payment order is open. Continue checkout or refresh the status."
	case opStatus == "failed" || opStatus == "abandoned":
		view.Status = "failed"
		view.Message = "Payment was not completed. You can try again while the quotation is valid."
	case quote.Lifecycle == "expired" || (quote.Lifecycle == "issued" && !s.now().UTC().Before(quote.Expires)):
		view.Status = "expired"
		view.Retryable = false
		view.Payable = false
		view.Message = "This quotation has expired. Edit the campaign and submit it again at current prices."
	}
	if quote.Lifecycle == "cancelled" || quote.Lifecycle == "superseded" {
		view.Status = "expired"
		view.Retryable = false
		view.Payable = false
		view.Message = "This quotation is no longer payable."
	}
	return view, nil
}

func (s *Service) readQuote(ctx context.Context, companyID, quoteID string) (quoteRow, error) {
	var quote quoteRow
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, campaign_id::text, company_id::text, version, lifecycle_status, currency, total_paise, expires_at,
		  reference, campaign_ref, campaign_name, recipient_count, delivery_mode, purpose
		FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid
	`, quoteID, companyID).Scan(
		&quote.ID, &quote.CampaignID, &quote.CompanyID, &quote.Version, &quote.Lifecycle, &quote.Currency, &quote.Total, &quote.Expires,
		&quote.Reference, &quote.CampaignRef, &quote.CampaignName, &quote.RecipientCount, &quote.DeliveryMode, &quote.Purpose,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return quoteRow{}, platform.ErrNotFound
	}
	return quote, err
}
