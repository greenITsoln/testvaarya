package payment

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
)

// Fixture is the automated-test provider. It does not call a network.
type Fixture struct {
	mu       sync.Mutex
	secret   []byte
	orders   map[string]*simOrder
	failNext bool
	seq      int
}

// NewFixture returns an isolated in-memory provider for tests.
func NewFixture() *Fixture {
	sum := sha256.Sum256([]byte("varyaa-fixture-provider"))
	return &Fixture{secret: sum[:], orders: map[string]*simOrder{}}
}

func (f *Fixture) Name() string      { return "fixture" }
func (f *Fixture) Account() string   { return "acc_fixture" }
func (f *Fixture) PublicKey() string { return "fixture" }

// FailNextCreate reports an ambiguous provider result and stores no order.
func (f *Fixture) FailNextCreate() {
	f.mu.Lock()
	f.failNext = true
	f.mu.Unlock()
}

func (f *Fixture) CreateOrder(_ context.Context, in OrderRequest) (CreatedOrder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext {
		f.failNext = false
		return CreatedOrder{}, ErrAmbiguous
	}
	if in.Currency != "INR" || in.AmountPaise <= 0 {
		return CreatedOrder{}, errors.New("fixture rejected the order")
	}
	f.seq++
	id := "order_fixture_" + randomID()
	f.orders[id] = &simOrder{ID: id, Amount: in.AmountPaise, Currency: in.Currency, Status: "created", Notes: in.Notes}
	return CreatedOrder{ProviderOrderID: id, AmountPaise: in.AmountPaise, Currency: in.Currency, Status: "created"}, nil
}

func (f *Fixture) Payment(_ context.Context, paymentID string) (PaymentView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, order := range f.orders {
		for _, payment := range order.Payments {
			if payment.ProviderPaymentID == paymentID {
				return payment, nil
			}
		}
	}
	return PaymentView{}, errors.New("payment not found")
}

func (f *Fixture) Order(_ context.Context, orderID string) (OrderView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order, ok := f.orders[orderID]
	if !ok {
		return OrderView{}, errors.New("order not found")
	}
	return OrderView{ProviderOrderID: order.ID, AmountPaise: order.Amount, Currency: order.Currency, Status: order.Status}, nil
}

func (f *Fixture) OrderPayments(_ context.Context, orderID string) ([]PaymentView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order, ok := f.orders[orderID]
	if !ok {
		return nil, errors.New("order not found")
	}
	out := make([]PaymentView, len(order.Payments))
	copy(out, order.Payments)
	return out, nil
}

func (f *Fixture) VerifyCheckout(orderID, paymentID, signature string) error {
	if !validMAC(f.secret, CheckoutMessage(orderID, paymentID), signature) {
		return errors.New("invalid checkout signature")
	}
	return nil
}

func (f *Fixture) VerifyWebhook(body []byte, signature string) error {
	if !validMAC(f.secret, string(body), signature) {
		return errors.New("invalid webhook signature")
	}
	return nil
}
