package payment

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckoutSignature(t *testing.T) {
	sim := NewSimulator("seed")
	signature := sim.SignCheckout("order_local_1", "pay_local_1")
	if err := sim.VerifyCheckout("order_local_1", "pay_local_1", signature); err != nil {
		t.Fatal(err)
	}
	if err := sim.VerifyCheckout("order_local_1", "pay_local_1", "abcd"); err == nil {
		t.Fatal("forged checkout signature accepted")
	}
	body := []byte(`{"event":"payment.captured"}`)
	if err := sim.VerifyWebhook(body, sim.SignWebhook(body)); err != nil {
		t.Fatal(err)
	}
	if err := sim.VerifyWebhook(body, sim.SignWebhook([]byte(`{"event":"other"}`))); err == nil {
		t.Fatal("forged webhook accepted")
	}
}

func TestRazorpayOrderUsesDocumentedRequest(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "api.razorpay.com" {
			t.Fatal("external host")
		}
		user, pass, ok := r.BasicAuth()
		if !ok || user != "rzp_test_key" || pass != "secret-value" {
			t.Fatal("auth")
		}
		raw, _ := io.ReadAll(r.Body)
		seen = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"order_test_1","amount":2124000,"currency":"INR","status":"created"}`))
	}))
	defer server.Close()
	client, err := NewRazorpay(RazorpayConfig{
		KeyID: "rzp_test_key", KeySecret: "secret-value", WebhookSecret: "webhook-secret", AccountID: "acc_test",
		Doer: server.Client(), Host: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	order, err := client.CreateOrder(context.Background(), OrderRequest{AmountPaise: 2_124_000, Currency: "INR", Receipt: "receipt1", Notes: map[string]string{"purpose": "initial"}})
	if err != nil || order.ProviderOrderID != "order_test_1" || order.AmountPaise != 2_124_000 || order.Currency != "INR" {
		t.Fatalf("%#v %v", order, err)
	}
	if !strings.Contains(seen, `"amount":2124000`) || !strings.Contains(seen, `"currency":"INR"`) {
		t.Fatalf("body %s", seen)
	}
	if err := client.VerifyCheckout("order_test_1", "pay_test_1", sign([]byte("secret-value"), CheckoutMessage("order_test_1", "pay_test_1"))); err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"ok":true}`)
	if err := client.VerifyWebhook(body, sign([]byte("webhook-secret"), string(body))); err != nil {
		t.Fatal(err)
	}
}

func TestRazorpayNetworkStaysDisabled(t *testing.T) {
	client, err := NewRazorpay(RazorpayConfig{KeyID: "rzp_test_key", KeySecret: "secret-value", WebhookSecret: "webhook-secret", AccountID: "acc_test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.CreateOrder(context.Background(), OrderRequest{AmountPaise: 100, Currency: "INR"}); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("expected disabled network, got %v", err)
	}
}

func TestFixtureAmbiguousCreateStoresNothing(t *testing.T) {
	fixture := NewFixture()
	fixture.FailNextCreate()
	if _, err := fixture.CreateOrder(context.Background(), OrderRequest{AmountPaise: 100, Currency: "INR"}); err != ErrAmbiguous {
		t.Fatal(err)
	}
	if _, err := fixture.Order(context.Background(), "missing"); err == nil {
		t.Fatal("ambiguous create stored an order")
	}
}
