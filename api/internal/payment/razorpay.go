package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const razorpayHost = "https://api.razorpay.com"

// Razorpay is the Standard Checkout and Orders API client.
// Network calls to api.razorpay.com stay disabled unless explicitly enabled for a production process.
type Razorpay struct {
	keyID         string
	keySecret     string
	webhookSecret string
	account       string
	network       bool
	doer          interface {
		Do(*http.Request) (*http.Response, error)
	}
	host string
}

// RazorpayConfig is the non-secret shape plus secrets held only on the server.
type RazorpayConfig struct {
	KeyID         string
	KeySecret     string
	WebhookSecret string
	AccountID     string
	Network       bool
	Doer          interface {
		Do(*http.Request) (*http.Response, error)
	}
	Host string
}

// NewRazorpay builds a provider. A nil transport uses a short timeout client.
func NewRazorpay(cfg RazorpayConfig) (*Razorpay, error) {
	if cfg.KeyID == "" || cfg.KeySecret == "" || cfg.WebhookSecret == "" {
		return nil, errors.New("razorpay credentials are required")
	}
	host := cfg.Host
	if host == "" {
		host = razorpayHost
	}
	doer := cfg.Doer
	if doer == nil {
		doer = &http.Client{Timeout: 8 * time.Second}
	}
	return &Razorpay{
		keyID: cfg.KeyID, keySecret: cfg.KeySecret, webhookSecret: cfg.WebhookSecret,
		account: cfg.AccountID, network: cfg.Network, doer: doer, host: strings.TrimRight(host, "/"),
	}, nil
}

func (r *Razorpay) Name() string      { return "razorpay" }
func (r *Razorpay) Account() string   { return r.account }
func (r *Razorpay) PublicKey() string { return r.keyID }

func (r *Razorpay) CreateOrder(ctx context.Context, in OrderRequest) (CreatedOrder, error) {
	body, _ := json.Marshal(map[string]any{
		"amount": in.AmountPaise, "currency": in.Currency, "receipt": in.Receipt, "notes": in.Notes,
	})
	raw, err := r.call(ctx, http.MethodPost, "/v1/orders", body)
	if err != nil {
		return CreatedOrder{}, err
	}
	var payload struct {
		ID       string `json:"id"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.ID == "" {
		return CreatedOrder{}, ErrAmbiguous
	}
	return CreatedOrder{ProviderOrderID: payload.ID, AmountPaise: payload.Amount, Currency: payload.Currency, Status: payload.Status}, nil
}

func (r *Razorpay) Payment(ctx context.Context, paymentID string) (PaymentView, error) {
	raw, err := r.call(ctx, http.MethodGet, "/v1/payments/"+url.PathEscape(paymentID), nil)
	if err != nil {
		return PaymentView{}, err
	}
	return decodePayment(raw)
}

func (r *Razorpay) Order(ctx context.Context, orderID string) (OrderView, error) {
	raw, err := r.call(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(orderID), nil)
	if err != nil {
		return OrderView{}, err
	}
	var payload struct {
		ID       string `json:"id"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.ID == "" {
		return OrderView{}, ErrAmbiguous
	}
	return OrderView{ProviderOrderID: payload.ID, AmountPaise: payload.Amount, Currency: payload.Currency, Status: payload.Status}, nil
}

func (r *Razorpay) OrderPayments(ctx context.Context, orderID string) ([]PaymentView, error) {
	raw, err := r.call(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(orderID)+"/payments", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, ErrAmbiguous
	}
	out := make([]PaymentView, 0, len(payload.Items))
	for _, item := range payload.Items {
		view, err := decodePayment(item)
		if err != nil {
			return nil, err
		}
		out = append(out, view)
	}
	return out, nil
}

func (r *Razorpay) VerifyCheckout(orderID, paymentID, signature string) error {
	if !validMAC([]byte(r.keySecret), CheckoutMessage(orderID, paymentID), signature) {
		return errors.New("invalid checkout signature")
	}
	return nil
}

func (r *Razorpay) VerifyWebhook(body []byte, signature string) error {
	if !validMAC([]byte(r.webhookSecret), string(body), signature) {
		return errors.New("invalid webhook signature")
	}
	return nil
}

func (r *Razorpay) call(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	if strings.HasPrefix(r.host, razorpayHost) && !r.network {
		return nil, errors.New("razorpay network is disabled")
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.host+path, reader)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(r.keyID, r.keySecret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := r.doer.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, ErrAmbiguous
		}
		return nil, ErrAmbiguous
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, ErrAmbiguous
	}
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return nil, ErrAmbiguous
	}
	if res.StatusCode >= 400 {
		return nil, errors.New("razorpay rejected the request")
	}
	return raw, nil
}

func decodePayment(raw []byte) (PaymentView, error) {
	var payload struct {
		ID       string `json:"id"`
		OrderID  string `json:"order_id"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Status   string `json:"status"`
		Captured bool   `json:"captured"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.ID == "" {
		return PaymentView{}, ErrAmbiguous
	}
	return PaymentView{
		ProviderPaymentID: payload.ID, ProviderOrderID: payload.OrderID, AmountPaise: payload.Amount,
		Currency: payload.Currency, Status: payload.Status, Captured: payload.Captured || payload.Status == "captured",
	}, nil
}
