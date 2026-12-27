package payment

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/platform"
)

type incoming struct {
	Account   string
	Name      string
	EventID   string
	OrderID   string
	PaymentID string
	Amount    int64
	Currency  string
	Status    string
	Captured  bool
	Version   string
	Purpose   string
	QuoteID   string
	RefundID  string
	DisputeID string
}

// ProcessWebhook verifies the raw body before any database write.
func (s *Service) ProcessWebhook(ctx context.Context, body []byte, signature, eventID string) error {
	if s.provider == nil {
		return fail(http.StatusServiceUnavailable, "payment_configuration_required", "Payment is not configured.")
	}
	if err := s.provider.VerifyWebhook(body, signature); err != nil {
		return fail(http.StatusBadRequest, "invalid_signature", "The webhook signature was rejected.")
	}
	if eventID == "" {
		return fail(http.StatusBadRequest, "invalid_event", "The webhook event id is missing.")
	}
	event, err := parseEvent(body)
	if err != nil {
		return fail(http.StatusBadRequest, "invalid_event", "The webhook could not be read.")
	}
	event.EventID = eventID
	return s.tx(ctx, func(tx pgx.Tx) error {
		sum := sha256.Sum256(body)
		var inserted bool
		err := tx.QueryRow(ctx, `
			INSERT INTO provider_events (
			  provider, provider_event_id, event_type, provider_order_id, provider_payment_id, amount_paise, currency, payload_sha256
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (provider, provider_event_id) DO NOTHING
			RETURNING true
		`, s.provider.Name(), eventID, event.Name, event.OrderID, event.PaymentID, event.Amount, event.Currency, sum[:]).Scan(&inserted)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, `
				UPDATE provider_events SET disposition='duplicate', processed_at=COALESCE(processed_at, $3)
				WHERE provider=$1 AND provider_event_id=$2
			`, s.provider.Name(), eventID, s.now().UTC())
			return err
		}
		if err != nil {
			return err
		}
		if !inserted {
			return nil
		}
		if err := s.apply(ctx, tx, event); err != nil {
			return err
		}
		if fault := s.takeFault(); fault != nil {
			return fault
		}
		return nil
	})
}

func parseEvent(body []byte) (incoming, error) {
	var root struct {
		Account string `json:"account_id"`
		Event   string `json:"event"`
		Payload struct {
			Payment struct {
				Entity json.RawMessage `json:"entity"`
			} `json:"payment"`
			Refund struct {
				Entity json.RawMessage `json:"entity"`
			} `json:"refund"`
			Dispute struct {
				Entity json.RawMessage `json:"entity"`
			} `json:"dispute"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(body, &root); err != nil {
		return incoming{}, err
	}
	event := incoming{Account: root.Account, Name: root.Event}
	if len(root.Payload.Payment.Entity) > 0 {
		var entity struct {
			ID       string          `json:"id"`
			OrderID  string          `json:"order_id"`
			Amount   int64           `json:"amount"`
			Currency string          `json:"currency"`
			Status   string          `json:"status"`
			Captured bool            `json:"captured"`
			Notes    json.RawMessage `json:"notes"`
		}
		if err := json.Unmarshal(root.Payload.Payment.Entity, &entity); err != nil {
			return incoming{}, err
		}
		event.PaymentID = entity.ID
		event.OrderID = entity.OrderID
		event.Amount = entity.Amount
		event.Currency = entity.Currency
		event.Status = entity.Status
		event.Captured = entity.Captured || entity.Status == "captured"
		notes, _ := objectNotes(entity.Notes)
		event.Version = notes["quotation_version"]
		event.Purpose = notes["purpose"]
		event.QuoteID = notes["quotation_id"]
	}
	if len(root.Payload.Refund.Entity) > 0 {
		var entity struct {
			ID        string `json:"id"`
			PaymentID string `json:"payment_id"`
			Amount    int64  `json:"amount"`
			Currency  string `json:"currency"`
		}
		if err := json.Unmarshal(root.Payload.Refund.Entity, &entity); err != nil {
			return incoming{}, err
		}
		event.RefundID = entity.ID
		if event.PaymentID == "" {
			event.PaymentID = entity.PaymentID
		}
		if event.Amount == 0 {
			event.Amount = entity.Amount
		}
		if event.Currency == "" {
			event.Currency = entity.Currency
		}
	}
	if len(root.Payload.Dispute.Entity) > 0 {
		var entity struct {
			ID        string `json:"id"`
			PaymentID string `json:"payment_id"`
			Amount    int64  `json:"amount"`
			Currency  string `json:"currency"`
		}
		if err := json.Unmarshal(root.Payload.Dispute.Entity, &entity); err != nil {
			return incoming{}, err
		}
		event.DisputeID = entity.ID
		if event.PaymentID == "" {
			event.PaymentID = entity.PaymentID
		}
	}
	return event, nil
}

func objectNotes(raw json.RawMessage) (map[string]string, error) {
	if len(raw) == 0 || string(raw) == "null" || string(raw) == "[]" {
		return map[string]string{}, nil
	}
	var notes map[string]string
	if err := json.Unmarshal(raw, &notes); err != nil {
		return map[string]string{}, err
	}
	return notes, nil
}

func (s *Service) apply(ctx context.Context, tx pgx.Tx, event incoming) error {
	now := s.now().UTC()
	if event.Account == "" || event.Account != s.provider.Account() {
		return s.review(ctx, tx, event, "", "", "", "unexpected_account", now)
	}
	if event.RefundID != "" {
		return s.recordRefund(ctx, tx, event, now)
	}
	if event.DisputeID != "" {
		return s.recordDispute(ctx, tx, event, now)
	}
	if event.Name != "payment.captured" && event.Name != "payment.failed" && event.Name != "payment.authorized" && event.Name != "order.paid" {
		return s.finish(ctx, tx, event.EventID, "ignored", now)
	}
	if event.Name == "payment.authorized" || (event.Name == "order.paid" && !event.Captured) {
		return s.finish(ctx, tx, event.EventID, "ignored", now)
	}
	if event.Name == "payment.failed" {
		return s.failPayment(ctx, tx, event, now)
	}
	if !event.Captured || event.Status != "captured" {
		return s.finish(ctx, tx, event.EventID, "ignored", now)
	}
	return s.capture(ctx, tx, event, now)
}

func (s *Service) capture(ctx context.Context, tx pgx.Tx, event incoming, now time.Time) error {
	var opID, companyID, campaignID, quoteID, purpose, opStatus string
	var version int
	var amount int64
	err := tx.QueryRow(ctx, `
		SELECT id::text, company_id::text, COALESCE(campaign_id::text, ''), quotation_id::text, purpose,
		  COALESCE(quotation_version, 0), COALESCE(amount_paise, 0), status
		FROM payment_operations
		WHERE provider=$1 AND provider_order_id=$2
		FOR UPDATE
	`, s.provider.Name(), event.OrderID).Scan(&opID, &companyID, &campaignID, &quoteID, &purpose, &version, &amount, &opStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.review(ctx, tx, event, "", "", "", "unexpected_order", now)
	}
	if err != nil {
		return err
	}
	var status string
	var deadlinePolicy, explicit string
	var selectionDeadline *time.Time
	err = tx.QueryRow(ctx, `SELECT status, deadline_policy, COALESCE(explicit_deadline::text, ''), selection_deadline FROM campaigns WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE`, campaignID, companyID).Scan(&status, &deadlinePolicy, &explicit, &selectionDeadline)
	if err != nil {
		return err
	}
	var lifecycle, currency string
	var total int64
	var quoteVersion int
	var expires time.Time
	err = tx.QueryRow(ctx, `
		SELECT lifecycle_status, currency, total_paise, version, expires_at
		FROM quotations WHERE id=$1::uuid AND company_id=$2::uuid FOR UPDATE
	`, quoteID, companyID).Scan(&lifecycle, &currency, &total, &quoteVersion, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.review(ctx, tx, event, companyID, campaignID, quoteID, "unknown_quotation", now)
	}
	if err != nil {
		return err
	}
	var existingPayment string
	err = tx.QueryRow(ctx, `SELECT provider_payment_id FROM payment_captures WHERE provider=$1 AND provider_payment_id=$2`, s.provider.Name(), event.PaymentID).Scan(&existingPayment)
	if err == nil {
		return s.finish(ctx, tx, event.EventID, "duplicate", now)
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var effectiveID, effectivePayment string
	err = tx.QueryRow(ctx, `SELECT id::text, provider_payment_id FROM payment_captures WHERE quotation_id=$1::uuid AND effective FOR UPDATE`, quoteID).Scan(&effectiveID, &effectivePayment)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if effectiveID != "" && effectivePayment != event.PaymentID {
		if _, err := s.insertCapture(ctx, tx, opID, quoteID, companyID, campaignID, purpose, quoteVersion, event, now, false); err != nil {
			return err
		}
		return s.review(ctx, tx, event, companyID, campaignID, quoteID, "second_capture", now)
	}
	batchStatus := ""
	if purpose == "incremental" {
		err := tx.QueryRow(ctx, `SELECT status FROM funding_batches WHERE quotation_id=$1::uuid`, quoteID).Scan(&batchStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			batchStatus = "missing"
		} else if err != nil {
			return err
		}
	}
	reason := ""
	switch {
	case event.Currency != "INR" || currency != "INR":
		reason = "wrong_currency"
	case event.Amount != total || amount != total:
		reason = "wrong_amount"
	case event.QuoteID != "" && event.QuoteID != quoteID:
		reason = "wrong_quotation"
	case event.Version != "" && event.Version != itoa(quoteVersion):
		reason = "wrong_version"
	case event.Purpose != "" && event.Purpose != purpose:
		reason = "contradictory_event"
	case purpose == "incremental" && status == "cancelled":
		reason = "payment_after_cancellation"
	case purpose == "incremental" && batchStatus == "cancelled":
		reason = "cancelled_funding_batch"
	case purpose == "incremental" && batchStatus == "missing":
		reason = "cancelled_funding_batch"
	case purpose == "incremental" && (selectionDeadline == nil || !now.Before(*selectionDeadline)):
		reason = "payment_after_deadline"
	case lifecycle == "expired" || (lifecycle == "issued" && !now.Before(expires)):
		reason = "expired_quotation"
	case lifecycle != "issued":
		reason = "superseded_quotation"
	case status == "draft":
		reason = "superseded_quotation"
	case purpose == "initial" && status != "awaiting_payment":
		reason = "campaign_not_payable"
	case purpose == "incremental" && status != "live":
		reason = "incremental_before_activation"
	}
	if reason != "" {
		if event.Currency == "INR" {
			if _, err := s.insertCapture(ctx, tx, opID, quoteID, companyID, campaignID, purpose, quoteVersion, event, now, false); err != nil {
				return err
			}
		}
		_, _ = tx.Exec(ctx, `UPDATE payment_operations SET status='review', updated_at=$2 WHERE id=$1::uuid AND status <> 'captured'`, opID, now)
		return s.review(ctx, tx, event, companyID, campaignID, quoteID, reason, now)
	}
	var explicitTime *time.Time
	if purpose == "initial" && deadlinePolicy == "explicit" {
		parsed, ok := campaign.ParseDate(explicit)
		if !ok || campaign.DateBeforeToday(parsed, now) {
			if _, err := s.insertCapture(ctx, tx, opID, quoteID, companyID, campaignID, purpose, quoteVersion, event, now, false); err != nil {
				return err
			}
			_, _ = tx.Exec(ctx, `UPDATE payment_operations SET status='review', updated_at=$2 WHERE id=$1::uuid AND status <> 'captured'`, opID, now)
			return s.review(ctx, tx, event, companyID, campaignID, quoteID, "invalid_deadline", now)
		}
		explicitTime = &parsed
	}
	captureID, err := s.insertCapture(ctx, tx, opID, quoteID, companyID, campaignID, purpose, quoteVersion, event, now, true)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO ledger_entries (company_id, campaign_id, quotation_id, capture_id, purpose, direction, amount_paise, currency)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, 'credit', $6, 'INR')
	`, companyID, campaignID, quoteID, captureID, purpose, total); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payment_operations SET status='captured', provider_status='captured', updated_at=$2 WHERE id=$1::uuid`, opID, now); err != nil {
		return err
	}
	if purpose == "incremental" {
		if err := s.fundIncremental(ctx, tx, companyID, campaignID, quoteID, captureID, total, event, now); err != nil {
			return err
		}
		return s.finish(ctx, tx, event.EventID, "applied", now)
	}
	projected := campaign.Project(now, explicitTime, nil, false)
	deadline, err := time.Parse(time.RFC3339, projected.DeadlineExclusive)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		UPDATE campaigns
		SET status='live', paid_at=$2, activated_at=$2, selection_deadline=$3, version=version+1, current_step='payment', updated_at=$2
		WHERE id=$1::uuid AND company_id=$4::uuid AND status='awaiting_payment'
	`, campaignID, now, deadline, companyID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fail(http.StatusConflict, "conflict", "The campaign changed before payment could be applied.")
	}
	if _, err := tx.Exec(ctx, `UPDATE quotations SET lifecycle_status='settled', lifecycle_changed_at=$2 WHERE id=$1::uuid AND lifecycle_status='issued'`, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO campaign_activations (campaign_id, quotation_id, capture_id, activated_at, selection_deadline)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5)
	`, campaignID, quoteID, captureID, now, deadline); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO funded_participations (campaign_id, company_id, recipient_id, quotation_id, entitlement_paise, purpose)
		SELECT $1::uuid, $2::uuid, recipient_id, quotation_id, amount_paise, 'initial'
		FROM quotation_entitlements WHERE quotation_id=$3::uuid
	`, campaignID, companyID, quoteID); err != nil {
		return err
	}
	if err := snapshotContacts(ctx, tx, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ('payment.confirmed', 'campaign', $1, $2, '/internal/admin/quotations', $3::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, campaignID, "Payment confirmed for "+event.OrderID, companyID); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"entityId": campaignID, "purpose": "initial", "amountPaise": total})
	if _, err := tx.Exec(ctx, `INSERT INTO outbox (company_id, event_type, payload) VALUES ($1::uuid, 'payment.confirmed', $2::jsonb)`, companyID, payload); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES (NULL, $1::uuid, 'campaign.activated', 'campaign', $2, $3, $4::jsonb)
	`, companyID, campaignID, "payment:"+event.EventID, metadata(map[string]any{"quotationId": quoteID, "amountPaise": total, "providerPaymentId": event.PaymentID})); err != nil {
		return err
	}
	return s.finish(ctx, tx, event.EventID, "applied", now)
}

func (s *Service) fundIncremental(ctx context.Context, tx pgx.Tx, companyID, campaignID, quoteID, captureID string, total int64, event incoming, now time.Time) error {
	tag, err := tx.Exec(ctx, `
		INSERT INTO funded_participations (campaign_id, company_id, recipient_id, quotation_id, entitlement_paise, purpose, state)
		SELECT $1::uuid, $2::uuid, recipient_id, quotation_id, amount_paise, 'incremental', 'funded'
		FROM quotation_entitlements WHERE quotation_id=$3::uuid
	`, campaignID, companyID, quoteID)
	if err != nil {
		return err
	}
	var entitled int64
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM quotation_entitlements WHERE quotation_id=$1::uuid`, quoteID).Scan(&entitled); err != nil {
		return err
	}
	if tag.RowsAffected() != entitled || entitled == 0 {
		return fail(http.StatusConflict, "conflict", "The additional recipients could not be funded.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE campaign_participants SET lifecycle='active'
		WHERE campaign_id=$1::uuid AND lifecycle='pending_funding'
		  AND recipient_id IN (SELECT recipient_id FROM quotation_entitlements WHERE quotation_id=$2::uuid)
	`, campaignID, quoteID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE funding_batches SET status='funded' WHERE quotation_id=$1::uuid AND status='quoted'`, quoteID); err != nil {
		return err
	}
	if err := snapshotContacts(ctx, tx, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE quotations SET lifecycle_status='settled', lifecycle_changed_at=$2 WHERE id=$1::uuid AND lifecycle_status='issued'`, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE finance_capabilities SET revoked_at=$2, token_sealed=NULL WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href, company_id)
		VALUES ('payment.confirmed', 'quotation', $1, 'Incremental payment confirmed', '/internal/admin/participation', $2::uuid)
		ON CONFLICT (event_type, entity_id) DO NOTHING
	`, quoteID, companyID); err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]any{"entityId": quoteID, "purpose": "incremental", "amountPaise": total, "campaignId": campaignID})
	if _, err := tx.Exec(ctx, `INSERT INTO outbox (company_id, event_type, payload) VALUES ($1::uuid, 'payment.incremental_confirmed', $2::jsonb)`, companyID, payload); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (actor_user_id, company_id, action, entity_type, entity_id, request_id, metadata)
		VALUES (NULL, $1::uuid, 'payment.incremental_confirmed', 'quotation', $2, $3, $4::jsonb)
	`, companyID, quoteID, "payment:"+event.EventID, metadata(map[string]any{"campaignId": campaignID, "amountPaise": total, "providerPaymentId": event.PaymentID}))
	_ = captureID
	return err
}

func snapshotContacts(ctx context.Context, tx pgx.Tx, quoteID string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO campaign_contacts (campaign_id, company_id, recipient_id, email, phone, email_verified_at)
		SELECT fp.campaign_id, fp.company_id, fp.recipient_id, r.email_normalized, r.phone, $2
		FROM funded_participations fp
		JOIN recipients r ON r.id = fp.recipient_id AND r.company_id = fp.company_id
		WHERE fp.quotation_id=$1::uuid
		ON CONFLICT (campaign_id, recipient_id) DO NOTHING
	`, quoteID, now)
	return err
}

func (s *Service) insertCapture(ctx context.Context, tx pgx.Tx, opID, quoteID, companyID, campaignID, purpose string, version int, event incoming, now time.Time, effective bool) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO payment_captures (
		  payment_operation_id, quotation_id, company_id, campaign_id, purpose, quotation_version, provider,
		  provider_payment_id, provider_order_id, amount_paise, currency, captured_at, effective
		) VALUES (
		  $1::uuid, $2::uuid, $3::uuid, $4::uuid, $5, $6, $7, $8, $9, $10, 'INR', $11, $12
		) RETURNING id::text
	`, opID, quoteID, companyID, campaignID, purpose, version, s.provider.Name(), event.PaymentID, event.OrderID, event.Amount, now, effective).Scan(&id)
	return id, err
}

func (s *Service) failPayment(ctx context.Context, tx pgx.Tx, event incoming, now time.Time) error {
	tag, err := tx.Exec(ctx, `
		UPDATE payment_operations SET status='failed', provider_status='failed', updated_at=$3
		WHERE provider=$1 AND provider_order_id=$2 AND status IN ('pending', 'uncertain', 'reserving')
	`, s.provider.Name(), event.OrderID, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 && event.OrderID != "" {
		var captured bool
		_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_operations WHERE provider=$1 AND provider_order_id=$2 AND status='captured')`, s.provider.Name(), event.OrderID).Scan(&captured)
		if captured {
			return s.finish(ctx, tx, event.EventID, "ignored", now)
		}
	}
	return s.finish(ctx, tx, event.EventID, "applied", now)
}

func (s *Service) recordRefund(ctx context.Context, tx pgx.Tx, event incoming, now time.Time) error {
	var capture any
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM payment_captures WHERE provider=$1 AND provider_payment_id=$2`, s.provider.Name(), event.PaymentID).Scan(&id); err == nil && id != "" {
		capture = id
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO refund_references (capture_id, provider_refund_id, provider_payment_id, amount_paise, currency, status, notes)
		VALUES ($1::uuid, $2, $3, NULLIF($4, 0), NULLIF($5, ''), 'recorded', 'provider refund reference')
		ON CONFLICT (provider_refund_id) DO NOTHING
	`, capture, event.RefundID, event.PaymentID, event.Amount, event.Currency)
	if err != nil {
		return err
	}
	return s.finish(ctx, tx, event.EventID, "applied", now)
}

func (s *Service) recordDispute(ctx context.Context, tx pgx.Tx, event incoming, now time.Time) error {
	var capture any
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM payment_captures WHERE provider=$1 AND provider_payment_id=$2`, s.provider.Name(), event.PaymentID).Scan(&id); err == nil && id != "" {
		capture = id
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO dispute_references (capture_id, provider_dispute_id, provider_payment_id, amount_paise, currency, notes)
		VALUES ($1::uuid, $2, $3, NULLIF($4, 0), NULLIF($5, ''), 'provider dispute reference')
		ON CONFLICT (provider_dispute_id) DO NOTHING
	`, capture, event.DisputeID, event.PaymentID, event.Amount, event.Currency)
	if err != nil {
		return err
	}
	return s.finish(ctx, tx, event.EventID, "review", now)
}

func (s *Service) review(ctx context.Context, tx pgx.Tx, event incoming, companyID, campaignID, quoteID, reason string, now time.Time) error {
	var exists bool
	if event.PaymentID != "" {
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payment_exceptions WHERE provider=$1 AND provider_payment_id=$2 AND reason=$3)`, s.provider.Name(), event.PaymentID, reason).Scan(&exists); err != nil {
			return err
		}
	}
	if exists {
		return s.finish(ctx, tx, event.EventID, "review", now)
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO payment_exceptions (
		  company_id, campaign_id, quotation_id, provider, provider_event_id, provider_payment_id, provider_order_id, reason, amount_paise, currency
		) VALUES (NULLIF($1, '')::uuid, NULLIF($2, '')::uuid, NULLIF($3, '')::uuid, $4, $5, $6, $7, $8, $9, $10)
	`, companyID, campaignID, quoteID, s.provider.Name(), event.EventID, event.PaymentID, event.OrderID, reason, event.Amount, event.Currency)
	if err != nil {
		return err
	}
	return s.finish(ctx, tx, event.EventID, "review", now)
}

func (s *Service) finish(ctx context.Context, tx pgx.Tx, eventID, disposition string, now time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE provider_events SET disposition=$3, processed_at=$4
		WHERE provider=$1 AND provider_event_id=$2
	`, s.provider.Name(), eventID, disposition, now)
	return err
}

// Simulate runs a local outcome through the same webhook processor.
func (s *Service) Simulate(ctx context.Context, companyID, campaignID, orderID, outcome string) (Status, error) {
	if s.appEnv == "production" || s.provider == nil || s.provider.Name() != "simulator" {
		return Status{}, platform.ErrNotFound
	}
	sim, ok := s.provider.(*Simulator)
	if !ok {
		return Status{}, platform.ErrNotFound
	}
	var quoteID, owner string
	err := s.pool.QueryRow(ctx, `
		SELECT quotation_id::text, company_id::text FROM payment_operations
		WHERE company_id=$1::uuid AND campaign_id=$2::uuid AND provider_order_id=$3
	`, companyID, campaignID, orderID).Scan(&quoteID, &owner)
	if errors.Is(err, pgx.ErrNoRows) || owner != companyID {
		return Status{}, platform.ErrNotFound
	}
	if err != nil {
		return Status{}, err
	}
	if outcome == "abandoned" || outcome == "delayed" {
		if outcome == "abandoned" {
			_, err = s.pool.Exec(ctx, `UPDATE payment_operations SET status='abandoned', provider_status='created', updated_at=$2 WHERE provider_order_id=$1 AND status='pending'`, orderID, s.now().UTC())
			if err != nil {
				return Status{}, err
			}
		}
		return s.statusForQuote(ctx, companyID, quoteID)
	}
	event, err := sim.Emit(orderID, outcome, "")
	if err != nil {
		return Status{}, fail(http.StatusUnprocessableEntity, "validation_failed", "This local payment outcome is not available.")
	}
	if err := s.ProcessWebhook(ctx, event.Body, event.Signature, event.EventID); err != nil {
		return Status{}, err
	}
	if outcome == "duplicate" {
		if err := s.ProcessWebhook(ctx, event.Body, event.Signature, event.EventID); err != nil {
			return Status{}, err
		}
	}
	return s.statusForQuote(ctx, companyID, quoteID)
}

func (s *Service) AcknowledgeForFinance(ctx context.Context, token, orderID, paymentID, signature string) (Status, error) {
	companyID, _, campaignID, err := s.financeScope(ctx, token)
	if err != nil {
		return Status{}, err
	}
	return s.AcknowledgeCheckout(ctx, companyID, campaignID, orderID, paymentID, signature)
}

func (s *Service) SimulateForFinance(ctx context.Context, token, orderID, outcome string) (Status, error) {
	companyID, _, campaignID, err := s.financeScope(ctx, token)
	if err != nil {
		return Status{}, err
	}
	return s.Simulate(ctx, companyID, campaignID, orderID, outcome)
}
