package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// ErrAmbiguous means the provider may already have created or changed an order.
var ErrAmbiguous = errors.New("provider outcome unknown")

// OrderRequest is the server-owned charge sent to a provider.
type OrderRequest struct {
	AttemptID   string
	AmountPaise int64
	Currency    string
	Receipt     string
	Notes       map[string]string
}

// CreatedOrder is a provider order id. Amounts stay in paise.
type CreatedOrder struct {
	ProviderOrderID string
	AmountPaise     int64
	Currency        string
	Status          string
}

// PaymentView is a provider payment. Card data is never part of this view.
type PaymentView struct {
	ProviderPaymentID string
	ProviderOrderID   string
	AmountPaise       int64
	Currency          string
	Status            string
	Captured          bool
}

// OrderView is the provider's current order state.
type OrderView struct {
	ProviderOrderID string
	AmountPaise     int64
	Currency        string
	Status          string
}

// Provider creates orders and checks signatures. Implementations must not invent capture rules.
type Provider interface {
	Name() string
	Account() string
	PublicKey() string
	CreateOrder(ctx context.Context, in OrderRequest) (CreatedOrder, error)
	Payment(ctx context.Context, paymentID string) (PaymentView, error)
	Order(ctx context.Context, orderID string) (OrderView, error)
	OrderPayments(ctx context.Context, orderID string) ([]PaymentView, error)
	VerifyCheckout(orderID, paymentID, signature string) error
	VerifyWebhook(body []byte, signature string) error
}

func sign(secret []byte, payload string) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func validMAC(secret []byte, payload, signature string) bool {
	expected := sign(secret, payload)
	got, err := hex.DecodeString(signature)
	want, err2 := hex.DecodeString(expected)
	if err != nil || err2 != nil || len(got) != len(want) {
		return false
	}
	return hmac.Equal(got, want)
}

// CheckoutMessage is Razorpay's documented checkout signature payload.
func CheckoutMessage(orderID, paymentID string) string {
	return orderID + "|" + paymentID
}
