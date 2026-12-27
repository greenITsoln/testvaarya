package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// Config is the process configuration. It never includes demo fixture data.
type Config struct {
	AppEnv                string
	Port                  string
	DatabaseURL           string
	WebOrigin             string
	TrustedWebOrigins     []string
	PublicAPIOrigin       string
	FileRoot              string
	SessionSecret         string
	OTPPepper             string
	TOTPKey               []byte
	EmailProvider         string
	SMTPHost              string
	SMTPPort              string
	SMTPFrom              string
	AWSRegion             string
	SESFrom               string
	PaymentProvider       string
	PaymentMode           string
	RazorpayKeyID         string
	RazorpayKeySecret     string
	RazorpayWebhookSecret string
	RazorpayAccountID     string
	RazorpayNetwork       bool
}

// Load reads process environment variables.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom validates the settings supplied by getenv.
func LoadFrom(getenv func(string) string) (Config, error) {
	appEnv := getenv("APP_ENV")
	switch appEnv {
	case "development", "test", "staging", "production":
	default:
		return Config{}, fmt.Errorf("APP_ENV must be development, test, staging, or production")
	}
	if getenv("VARYAA_DEMO_ADAPTER") == "1" && appEnv != "test" {
		return Config{}, fmt.Errorf("demo adapters are rejected outside isolated tests")
	}
	databaseURL := getenv("DATABASE_URL")
	if databaseURL == "" {
		return Config{}, fmt.Errorf("DATABASE_URL is required")
	}
	parsed, err := url.Parse(databaseURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "postgres" && parsed.Scheme != "postgresql") {
		return Config{}, fmt.Errorf("DATABASE_URL is invalid")
	}
	origin := getenv("WEB_ORIGIN")
	if origin == "" {
		return Config{}, fmt.Errorf("WEB_ORIGIN is required")
	}
	originURL, err := url.Parse(origin)
	if err != nil || originURL.Host == "" || (originURL.Scheme != "http" && originURL.Scheme != "https") {
		return Config{}, fmt.Errorf("WEB_ORIGIN is invalid")
	}
	port := getenv("PORT")
	if port == "" {
		if IsDeployed(appEnv) {
			return Config{}, fmt.Errorf("PORT is required")
		}
		port = "8080"
	}
	if IsDeployed(appEnv) {
		host := parsed.Hostname()
		if host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.Contains(databaseURL, "varyaa_local") {
			return Config{}, fmt.Errorf("%s DATABASE_URL must not use the local development database", appEnv)
		}
		if originURL.Scheme != "https" {
			return Config{}, fmt.Errorf("%s WEB_ORIGIN must be https", appEnv)
		}
	}
	sessionSecret := getenv("SESSION_SECRET")
	otpPepper := getenv("OTP_PEPPER")
	if len(sessionSecret) < 32 {
		return Config{}, fmt.Errorf("SESSION_SECRET must be at least 32 characters")
	}
	if len(otpPepper) < 32 {
		return Config{}, fmt.Errorf("OTP_PEPPER must be at least 32 characters")
	}
	totpKey, err := decodeTOTPKey(getenv("TOTP_ENCRYPTION_KEY"))
	if err != nil {
		return Config{}, err
	}
	provider := strings.ToLower(strings.TrimSpace(getenv("EMAIL_PROVIDER")))
	if provider == "" {
		return Config{}, fmt.Errorf("EMAIL_PROVIDER is required")
	}
	smtpHost := getenv("SMTP_HOST")
	smtpPort := getenv("SMTP_PORT")
	smtpFrom := getenv("SMTP_FROM")
	awsRegion := getenv("AWS_REGION")
	sesFrom := getenv("SES_FROM")
	switch appEnv {
	case "development":
		if provider != "mailpit" {
			return Config{}, fmt.Errorf("development EMAIL_PROVIDER must be mailpit")
		}
		if smtpHost == "" || smtpPort == "" || smtpFrom == "" {
			return Config{}, fmt.Errorf("SMTP_HOST, SMTP_PORT, and SMTP_FROM are required for mailpit")
		}
	case "test":
		if provider != "memory" && provider != "mailpit" {
			return Config{}, fmt.Errorf("test EMAIL_PROVIDER must be memory or mailpit")
		}
		if provider == "mailpit" && (smtpHost == "" || smtpPort == "" || smtpFrom == "") {
			return Config{}, fmt.Errorf("SMTP_HOST, SMTP_PORT, and SMTP_FROM are required for mailpit")
		}
	case "staging", "production":
		if provider != "ses" {
			return Config{}, fmt.Errorf("%s EMAIL_PROVIDER must be ses", appEnv)
		}
		if awsRegion == "" || sesFrom == "" {
			return Config{}, fmt.Errorf("AWS_REGION and SES_FROM are required for ses")
		}
		if weakSecret(sessionSecret) || weakSecret(otpPepper) || weakKey(totpKey) {
			return Config{}, fmt.Errorf("%s authentication secrets must be replaced", appEnv)
		}
	}
	payment, err := loadPayment(appEnv, getenv)
	if err != nil {
		return Config{}, err
	}
	fileRoot, err := resolveFileRoot(appEnv, getenv)
	if err != nil {
		return Config{}, err
	}
	publicAPIOrigin, err := loadPublicAPIOrigin(appEnv, getenv)
	if err != nil {
		return Config{}, err
	}
	trusted, err := parseTrustedWebOrigins(origin, getenv)
	if err != nil {
		return Config{}, err
	}
	return Config{
		AppEnv:                appEnv,
		Port:                  port,
		DatabaseURL:           databaseURL,
		WebOrigin:             origin,
		TrustedWebOrigins:     trusted,
		PublicAPIOrigin:       publicAPIOrigin,
		FileRoot:              fileRoot,
		SessionSecret:         sessionSecret,
		OTPPepper:             otpPepper,
		TOTPKey:               totpKey,
		EmailProvider:         provider,
		SMTPHost:              smtpHost,
		SMTPPort:              smtpPort,
		SMTPFrom:              smtpFrom,
		AWSRegion:             awsRegion,
		SESFrom:               sesFrom,
		PaymentProvider:       payment.provider,
		PaymentMode:           payment.mode,
		RazorpayKeyID:         payment.keyID,
		RazorpayKeySecret:     payment.keySecret,
		RazorpayWebhookSecret: payment.webhookSecret,
		RazorpayAccountID:     payment.accountID,
		RazorpayNetwork:       payment.network,
	}, nil
}

type paymentSettings struct {
	provider, mode, keyID, keySecret, webhookSecret, accountID string
	network                                                    bool
}

func loadPayment(appEnv string, getenv func(string) string) (paymentSettings, error) {
	provider := strings.ToLower(strings.TrimSpace(getenv("PAYMENT_PROVIDER")))
	mode := strings.ToLower(strings.TrimSpace(getenv("PAYMENT_MODE")))
	keyID := strings.TrimSpace(getenv("RAZORPAY_KEY_ID"))
	keySecret := getenv("RAZORPAY_KEY_SECRET")
	webhookSecret := getenv("RAZORPAY_WEBHOOK_SECRET")
	accountID := strings.TrimSpace(getenv("RAZORPAY_ACCOUNT_ID"))
	network := strings.EqualFold(strings.TrimSpace(getenv("RAZORPAY_HTTP")), "enabled")
	if provider == "" {
		if IsDeployed(appEnv) {
			return paymentSettings{}, fmt.Errorf("PAYMENT_PROVIDER is required")
		}
		provider = "simulator"
	}
	switch provider {
	case "simulator", "fixture":
		if IsDeployed(appEnv) {
			return paymentSettings{}, fmt.Errorf("%s payment provider must be razorpay", appEnv)
		}
		if mode == "" {
			mode = "local"
		}
		if mode != "local" {
			return paymentSettings{}, fmt.Errorf("PAYMENT_MODE for %s must be local", provider)
		}
		if network {
			return paymentSettings{}, fmt.Errorf("RAZORPAY_HTTP cannot be enabled for a simulated provider")
		}
	case "razorpay":
		if mode == "" {
			return paymentSettings{}, fmt.Errorf("PAYMENT_MODE is required")
		}
		if mode != "test" && mode != "live" {
			return paymentSettings{}, fmt.Errorf("PAYMENT_MODE for razorpay must be test or live")
		}
		if keyID == "" || keySecret == "" || webhookSecret == "" || accountID == "" {
			return paymentSettings{}, fmt.Errorf("RAZORPAY_KEY_ID, RAZORPAY_KEY_SECRET, RAZORPAY_WEBHOOK_SECRET and RAZORPAY_ACCOUNT_ID are required")
		}
		if appEnv == "staging" {
			if mode != "test" {
				return paymentSettings{}, fmt.Errorf("staging PAYMENT_MODE must be test")
			}
			if !strings.HasPrefix(keyID, "rzp_test_") {
				return paymentSettings{}, fmt.Errorf("staging requires Razorpay test credentials")
			}
		} else if appEnv != "production" && network {
			return paymentSettings{}, fmt.Errorf("RAZORPAY_HTTP cannot be enabled outside staging or production")
		}
		if IsDeployed(appEnv) {
			if fictionalPayment(keyID) || fictionalPayment(keySecret) || fictionalPayment(webhookSecret) || fictionalPayment(accountID) {
				return paymentSettings{}, fmt.Errorf("%s payment credentials must be replaced", appEnv)
			}
			if mode == "live" && !strings.HasPrefix(keyID, "rzp_live_") {
				return paymentSettings{}, fmt.Errorf("live PAYMENT_MODE requires a live Razorpay key id")
			}
			if mode == "test" && !strings.HasPrefix(keyID, "rzp_test_") {
				return paymentSettings{}, fmt.Errorf("test PAYMENT_MODE requires a test Razorpay key id")
			}
			if len(keySecret) < 16 || len(webhookSecret) < 16 {
				return paymentSettings{}, fmt.Errorf("%s payment secrets are too short", appEnv)
			}
		}
	default:
		return paymentSettings{}, fmt.Errorf("PAYMENT_PROVIDER must be simulator, fixture, or razorpay")
	}
	return paymentSettings{provider: provider, mode: mode, keyID: keyID, keySecret: keySecret, webhookSecret: webhookSecret, accountID: accountID, network: network}, nil
}

func fictionalPayment(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "replace-with") || strings.Contains(lower, "local-fixture") || strings.Contains(lower, "simulator") || strings.Contains(lower, "example") || strings.Contains(lower, "changeme")
}

func decodeTOTPKey(value string) ([]byte, error) {
	if value == "" {
		return nil, fmt.Errorf("TOTP_ENCRYPTION_KEY is required")
	}
	key, err := base64.StdEncoding.DecodeString(value)
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("TOTP_ENCRYPTION_KEY must be standard base64 for 32 bytes")
	}
	return key, nil
}

func weakSecret(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "replace-with") || strings.Contains(lower, "varyaa_local")
}

func weakKey(key []byte) bool {
	zeros := true
	for _, b := range key {
		if b != 0 && b != '0' {
			zeros = false
			break
		}
	}
	return zeros
}

// Addr returns the listen address, including a host-provided PORT.
func (c Config) Addr() string {
	if c.Port == "" {
		return ":8080"
	}
	if strings.Contains(c.Port, ":") {
		return c.Port
	}
	return ":" + c.Port
}
