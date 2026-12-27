package payment

import (
	"fmt"

	"varyaa/api/internal/config"
)

// Open selects the provider for this process. A missing real provider does not fall back to the simulator.
func Open(cfg config.Config) (Provider, error) {
	switch cfg.PaymentProvider {
	case "simulator":
		if config.IsDeployed(cfg.AppEnv) {
			return nil, fmt.Errorf("simulator payments are rejected in staging and production")
		}
		return NewSimulator(cfg.SessionSecret), nil
	case "fixture":
		if config.IsDeployed(cfg.AppEnv) {
			return nil, fmt.Errorf("fixture payments are rejected in staging and production")
		}
		return NewFixture(), nil
	case "razorpay":
		return NewRazorpay(RazorpayConfig{
			KeyID: cfg.RazorpayKeyID, KeySecret: cfg.RazorpayKeySecret, WebhookSecret: cfg.RazorpayWebhookSecret,
			AccountID: cfg.RazorpayAccountID, Network: cfg.RazorpayNetwork,
		})
	default:
		return nil, fmt.Errorf("payment provider is not configured")
	}
}
