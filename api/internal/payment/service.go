package payment

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"varyaa/api/internal/platform"
)

type rowQuery interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Checkout is the public order handed to Checkout. It never includes secrets.
type Checkout struct {
	PaymentOperationID string  `json:"paymentOperationId"`
	ProviderOrderID    string  `json:"providerOrderId"`
	AmountPaise        int64   `json:"amountPaise"`
	Currency           string  `json:"currency"`
	KeyID              string  `json:"keyId"`
	Provider           string  `json:"provider"`
	Mode               string  `json:"mode"`
	Prefill            Prefill `json:"prefill"`
	Status             string  `json:"status"`
}

// Prefill is billing contact only.
type Prefill struct {
	Email   string `json:"email,omitempty"`
	Contact string `json:"contact,omitempty"`
}

// Status is the persistent payment view used by HR and finance.
type Status struct {
	Status             string `json:"status"`
	CampaignStatus     string `json:"campaignStatus"`
	CampaignRef        string `json:"campaignRef"`
	CampaignName       string `json:"campaignName"`
	QuotationReference string `json:"quotationReference"`
	QuotationVersion   int    `json:"quotationVersion"`
	TotalPaise         int64  `json:"totalPaise"`
	Currency           string `json:"currency"`
	RecipientCount     int    `json:"recipientCount"`
	DeliveryMode       string `json:"deliveryMode"`
	ProviderOrderID    string `json:"providerOrderId,omitempty"`
	ProviderPaymentID  string `json:"providerPaymentId,omitempty"`
	SelectionDeadline  string `json:"selectionDeadline,omitempty"`
	SelectionLabel     string `json:"selectionLabel,omitempty"`
	ArrivalLabel       string `json:"arrivalLabel,omitempty"`
	PaidAt             string `json:"paidAt,omitempty"`
	Retryable          bool   `json:"retryable"`
	ManualReview       bool   `json:"manualReview"`
	Payable            bool   `json:"payable"`
	Resume             bool   `json:"resume"`
	InvitationNote     string `json:"invitationNote,omitempty"`
	AuthenticityNote   string `json:"authenticityNote,omitempty"`
	TeamMessage        string `json:"teamMessage,omitempty"`
	Message            string `json:"message"`
}

// Exception is an admin review row. It does not include payer secrets.
type Exception struct {
	ID                string `json:"id"`
	CompanyID         string `json:"companyId,omitempty"`
	CampaignID        string `json:"campaignId,omitempty"`
	QuotationID       string `json:"quotationId,omitempty"`
	Provider          string `json:"provider"`
	ProviderOrderID   string `json:"providerOrderId,omitempty"`
	ProviderPaymentID string `json:"providerPaymentId,omitempty"`
	Reason            string `json:"reason"`
	AmountPaise       *int64 `json:"amountPaise,omitempty"`
	Currency          string `json:"currency,omitempty"`
	Status            string `json:"status"`
}

// Service applies provider results to quotations and campaigns.
type Service struct {
	pool     *pgxpool.Pool
	provider Provider
	appEnv   string
	mode     string
	now      func() time.Time
	mu       sync.Mutex
	fault    error
}

func New(pool *pgxpool.Pool, provider Provider, appEnv, mode string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	if mode == "" {
		mode = "local"
	}
	return &Service{pool: pool, provider: provider, appEnv: appEnv, mode: mode, now: now}
}

// FailNext aborts the next webhook transaction once, after its writes, so the caller can retry.
func (s *Service) FailNext(err error) {
	s.mu.Lock()
	s.fault = err
	s.mu.Unlock()
}

func (s *Service) takeFault() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.fault
	s.fault = nil
	return err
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

func uniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

func fingerprint(quoteID string, version int, amount int64, purpose string) string {
	sum := sha256.Sum256([]byte(quoteID + "|" + itoa(version) + "|" + itoa64(amount) + "|" + purpose))
	return hexEncode(sum[:])
}

func itoa(value int) string {
	return itoa64(int64(value))
}

func itoa64(value int64) string {
	if value == 0 {
		return "0"
	}
	neg := value < 0
	if neg {
		value = -value
	}
	buf := [20]byte{}
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func hexEncode(value []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, len(value)*2)
	for i, b := range value {
		out[i*2] = digits[b>>4]
		out[i*2+1] = digits[b&0x0f]
	}
	return string(out)
}

func metadata(value map[string]any) string {
	raw, err := json.Marshal(platform.Metadata(value))
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (s *Service) requireAdmin(ctx context.Context, userID string) error {
	var role string
	err := s.pool.QueryRow(ctx, `SELECT platform_role FROM users WHERE id=$1::uuid`, userID).Scan(&role)
	if err != nil || role != "platform_admin" {
		return platform.ErrForbidden
	}
	return nil
}

// Exceptions lists open manual-review rows for a Varyaa admin.
func (s *Service) Exceptions(ctx context.Context, userID string) ([]Exception, error) {
	if err := s.requireAdmin(ctx, userID); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(company_id::text, ''), COALESCE(campaign_id::text, ''), COALESCE(quotation_id::text, ''),
		  provider, provider_order_id, provider_payment_id, reason, amount_paise, currency, status
		FROM payment_exceptions WHERE status = 'open' ORDER BY created_at DESC LIMIT 100
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Exception{}
	for rows.Next() {
		var item Exception
		if err := rows.Scan(&item.ID, &item.CompanyID, &item.CampaignID, &item.QuotationID, &item.Provider, &item.ProviderOrderID, &item.ProviderPaymentID, &item.Reason, &item.AmountPaise, &item.Currency, &item.Status); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func providerMode(appEnv, mode string) string {
	if mode != "" {
		return mode
	}
	if appEnv == "production" {
		return "live"
	}
	return "local"
}

// Mode is the configured provider mode.
func (s *Service) Mode() string {
	return providerMode(s.appEnv, s.mode)
}

// LocalSimulator reports whether the process is allowed to expose simulator controls.
func (s *Service) LocalSimulator() bool {
	return s.appEnv != "production" && s.provider != nil && s.provider.Name() == "simulator"
}

func httpStatus(err error) (*Error, bool) {
	var item *Error
	if errors.As(err, &item) {
		return item, true
	}
	if errors.Is(err, ErrAmbiguous) {
		return fail(http.StatusServiceUnavailable, "payment_uncertain", "The payment provider did not confirm the result. Wait and refresh before trying again."), true
	}
	return nil, false
}
