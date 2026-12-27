package payment

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
)

// Simulator is the local development provider. It keeps synthetic orders in memory.
type Simulator struct {
	secret  []byte
	account string
	mu      sync.Mutex
	orders  map[string]*simOrder
	fail    bool
}

type simOrder struct {
	ID       string
	Amount   int64
	Currency string
	Status   string
	Notes    map[string]string
	Payments []PaymentView
}

// NewSimulator returns a provider that never calls Razorpay.
func NewSimulator(seed string) *Simulator {
	sum := sha256.Sum256([]byte("varyaa-local-simulator:" + seed))
	return &Simulator{secret: sum[:], account: "acc_local", orders: map[string]*simOrder{}}
}

func (s *Simulator) Name() string      { return "simulator" }
func (s *Simulator) Account() string   { return s.account }
func (s *Simulator) PublicKey() string { return "local" }

// FailNextCreate makes the next order call ambiguous. No order is stored.
func (s *Simulator) FailNextCreate() {
	s.mu.Lock()
	s.fail = true
	s.mu.Unlock()
}

func (s *Simulator) CreateOrder(_ context.Context, in OrderRequest) (CreatedOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		s.fail = false
		return CreatedOrder{}, ErrAmbiguous
	}
	if in.AmountPaise <= 0 || in.Currency != "INR" {
		return CreatedOrder{}, errors.New("simulator rejected the order")
	}
	id := "order_local_" + randomID()
	notes := map[string]string{}
	for key, value := range in.Notes {
		notes[key] = value
	}
	s.orders[id] = &simOrder{ID: id, Amount: in.AmountPaise, Currency: in.Currency, Status: "created", Notes: notes}
	return CreatedOrder{ProviderOrderID: id, AmountPaise: in.AmountPaise, Currency: in.Currency, Status: "created"}, nil
}

func (s *Simulator) Payment(_ context.Context, paymentID string) (PaymentView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, order := range s.orders {
		for _, payment := range order.Payments {
			if payment.ProviderPaymentID == paymentID {
				return payment, nil
			}
		}
	}
	return PaymentView{}, errors.New("payment not found")
}

func (s *Simulator) Order(_ context.Context, orderID string) (OrderView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderID]
	if !ok {
		return OrderView{}, errors.New("order not found")
	}
	return OrderView{ProviderOrderID: order.ID, AmountPaise: order.Amount, Currency: order.Currency, Status: order.Status}, nil
}

func (s *Simulator) OrderPayments(_ context.Context, orderID string) ([]PaymentView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderID]
	if !ok {
		return nil, errors.New("order not found")
	}
	out := make([]PaymentView, len(order.Payments))
	copy(out, order.Payments)
	return out, nil
}

func (s *Simulator) VerifyCheckout(orderID, paymentID, signature string) error {
	if !validMAC(s.secret, CheckoutMessage(orderID, paymentID), signature) {
		return errors.New("invalid checkout signature")
	}
	return nil
}

func (s *Simulator) VerifyWebhook(body []byte, signature string) error {
	if !validMAC(s.secret, string(body), signature) {
		return errors.New("invalid webhook signature")
	}
	return nil
}

// SignWebhook returns the hex HMAC for a raw body.
func (s *Simulator) SignWebhook(body []byte) string {
	return sign(s.secret, string(body))
}

// SignCheckout returns the hex HMAC for a checkout response.
func (s *Simulator) SignCheckout(orderID, paymentID string) string {
	return sign(s.secret, CheckoutMessage(orderID, paymentID))
}

// Event is one synthetic webhook the simulator can feed through the normal processor.
type Event struct {
	Body      []byte
	Signature string
	EventID   string
}

// Emit builds a signed provider event for an existing synthetic order.
func (s *Simulator) Emit(orderID, outcome, eventID string) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderID]
	if !ok {
		return Event{}, errors.New("order not found")
	}
	if eventID == "" {
		eventID = "evt_local_" + randomID()
	}
	paymentID := "pay_local_" + randomID()
	amount := order.Amount
	currency := order.Currency
	status := "captured"
	captured := true
	eventName := "payment.captured"
	switch outcome {
	case "captured", "duplicate":
		order.Status = "paid"
	case "failed":
		status, captured, eventName = "failed", false, "payment.failed"
		order.Status = "attempted"
	case "authorized":
		status, captured, eventName = "authorized", false, "payment.authorized"
		order.Status = "attempted"
	case "amount_mismatch":
		amount = order.Amount + 1
		order.Status = "attempted"
	case "wrong_currency":
		currency = "USD"
		order.Status = "attempted"
	case "second_capture":
		order.Status = "paid"
	case "wrong_version":
		order.Status = "attempted"
	case "refund":
		eventName = "refund.processed"
		captured = false
		status = "processed"
	default:
		return Event{}, errors.New("unknown simulator outcome")
	}
	notes := order.Notes
	if outcome == "wrong_version" {
		notes = map[string]string{}
		for key, value := range order.Notes {
			notes[key] = value
		}
		notes["quotation_version"] = "999"
	}
	entity := map[string]any{
		"id": paymentID, "order_id": order.ID, "amount": amount, "currency": currency,
		"status": status, "captured": captured, "notes": notes,
	}
	payload := map[string]any{"entity": entity}
	wrapper := map[string]any{"payment": payload}
	if outcome == "refund" {
		entity = map[string]any{
			"id": "rfnd_local_" + randomID(), "payment_id": paymentID, "amount": amount,
			"currency": "INR", "status": "processed",
		}
		if len(order.Payments) > 0 {
			entity["payment_id"] = order.Payments[0].ProviderPaymentID
		}
		wrapper = map[string]any{"refund": map[string]any{"entity": entity}}
	} else {
		order.Payments = append(order.Payments, PaymentView{
			ProviderPaymentID: paymentID, ProviderOrderID: order.ID, AmountPaise: amount,
			Currency: currency, Status: status, Captured: captured,
		})
	}
	body, err := json.Marshal(map[string]any{
		"entity": "event", "account_id": s.account, "event": eventName, "payload": wrapper,
	})
	if err != nil {
		return Event{}, err
	}
	return Event{Body: body, Signature: sign(s.secret, string(body)), EventID: eventID}, nil
}

func randomID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
