package config_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"varyaa/api/internal/config"
)

func productionKey() string {
	return base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
}

func envWith(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func devEnv() map[string]string {
	return map[string]string{
		"APP_ENV":             "development",
		"DATABASE_URL":        "postgresql://varyaa:varyaa_local@localhost:5432/varyaa",
		"WEB_ORIGIN":          "http://localhost:5173",
		"SESSION_SECRET":      strings.Repeat("s", 32),
		"OTP_PEPPER":          strings.Repeat("p", 32),
		"TOTP_ENCRYPTION_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"EMAIL_PROVIDER":      "mailpit",
		"SMTP_HOST":           "127.0.0.1",
		"SMTP_PORT":           "1025",
		"SMTP_FROM":           "noreply@localhost",
		"AWS_REGION":          "ap-south-1",
		"SES_FROM":            "noreply@example.com",
	}
}

func TestDevelopmentConfig(t *testing.T) {
	cfg, err := config.LoadFrom(envWith(devEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.Addr() != ":8080" || cfg.EmailProvider != "mailpit" {
		t.Fatalf("port %#v", cfg.Port)
	}
}

func TestMissingConfigFails(t *testing.T) {
	_, err := config.LoadFrom(envWith(map[string]string{"APP_ENV": "development"}))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("expected missing database url, got %v", err)
	}
}

func TestDemoAdapterRejectedOutsideTests(t *testing.T) {
	base := devEnv()
	base["VARYAA_DEMO_ADAPTER"] = "1"
	if _, err := config.LoadFrom(envWith(base)); err == nil {
		t.Fatal("expected demo adapter to be rejected")
	}
	base["APP_ENV"] = "test"
	if _, err := config.LoadFrom(envWith(base)); err != nil {
		t.Fatal(err)
	}
}

func TestProductionRejectsLocalDatabaseAndMissingPort(t *testing.T) {
	prod := map[string]string{
		"APP_ENV":             "production",
		"DATABASE_URL":        "postgresql://app:secret@db.internal:5432/varyaa",
		"WEB_ORIGIN":          "https://varyaa.com",
		"SESSION_SECRET":      strings.Repeat("s", 48),
		"OTP_PEPPER":          strings.Repeat("p", 48),
		"TOTP_ENCRYPTION_KEY": productionKey(),
		"EMAIL_PROVIDER":      "ses",
		"AWS_REGION":          "ap-south-1",
		"SES_FROM":            "noreply@varyaa.com",
	}
	_, err := config.LoadFrom(envWith(prod))
	if err == nil || !strings.Contains(err.Error(), "PORT") {
		t.Fatalf("expected missing port, got %v", err)
	}
	local := map[string]string{}
	for k, v := range prod {
		local[k] = v
	}
	local["PORT"] = "8080"
	local["DATABASE_URL"] = "postgresql://varyaa:varyaa_local@localhost:5432/varyaa"
	if _, err = config.LoadFrom(envWith(local)); err == nil {
		t.Fatal("expected local production database to be rejected")
	}
	ok := map[string]string{}
	for k, v := range prod {
		ok[k] = v
	}
	ok["PORT"] = "9000"
	ok["PAYMENT_PROVIDER"] = "razorpay"
	ok["PAYMENT_MODE"] = "live"
	ok["RAZORPAY_KEY_ID"] = "rzp_live_merchantkey"
	ok["RAZORPAY_KEY_SECRET"] = "production-key-secret-value"
	ok["RAZORPAY_WEBHOOK_SECRET"] = "production-webhook-secret"
	ok["RAZORPAY_ACCOUNT_ID"] = "acc_MerchantAccount1"
	ok["PUBLIC_API_ORIGIN"] = "https://api.varyaa.com"
	ok["FILE_ROOT"] = `C:\varyaa\private-files`
	cfg, err := config.LoadFrom(envWith(ok))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr() != ":9000" || cfg.EmailProvider != "ses" || cfg.PublicAPIOrigin != "https://api.varyaa.com" {
		t.Fatalf("addr %s provider %s public %s", cfg.Addr(), cfg.EmailProvider, cfg.PublicAPIOrigin)
	}
}

func TestProductionRejectsLocalEmailAndDemoSecrets(t *testing.T) {
	base := map[string]string{
		"APP_ENV":             "production",
		"PORT":                "8080",
		"DATABASE_URL":        "postgresql://app:secret@db.internal:5432/varyaa",
		"WEB_ORIGIN":          "https://varyaa.com",
		"PUBLIC_API_ORIGIN":   "https://api.varyaa.com",
		"FILE_ROOT":           `C:\varyaa\private-files`,
		"SESSION_SECRET":      strings.Repeat("s", 48),
		"OTP_PEPPER":          strings.Repeat("p", 48),
		"TOTP_ENCRYPTION_KEY": productionKey(),
		"EMAIL_PROVIDER":      "mailpit",
		"SMTP_HOST":           "127.0.0.1",
		"SMTP_PORT":           "1025",
		"SMTP_FROM":           "noreply@localhost",
		"AWS_REGION":          "ap-south-1",
		"SES_FROM":            "noreply@varyaa.com",
	}
	if _, err := config.LoadFrom(envWith(base)); err == nil || !strings.Contains(err.Error(), "ses") {
		t.Fatalf("expected ses requirement, got %v", err)
	}
	base["EMAIL_PROVIDER"] = "memory"
	if _, err := config.LoadFrom(envWith(base)); err == nil {
		t.Fatal("expected memory provider to be rejected in production")
	}
	base["EMAIL_PROVIDER"] = "ses"
	base["SESSION_SECRET"] = "replace-with-local-session-secret-32chars"
	if _, err := config.LoadFrom(envWith(base)); err == nil || !strings.Contains(err.Error(), "secrets") {
		t.Fatalf("expected placeholder secret rejection, got %v", err)
	}
}

func TestPaymentConfiguration(t *testing.T) {
	dev, err := config.LoadFrom(envWith(devEnv()))
	if err != nil || dev.PaymentProvider != "simulator" || dev.PaymentMode != "local" || dev.RazorpayNetwork {
		t.Fatalf("%#v %v", dev.PaymentProvider, err)
	}
	prod := map[string]string{
		"APP_ENV": "production", "PORT": "8080",
		"DATABASE_URL": "postgresql://app:secret@db.internal:5432/varyaa", "WEB_ORIGIN": "https://varyaa.com",
		"PUBLIC_API_ORIGIN": "https://api.varyaa.com", "FILE_ROOT": `C:\varyaa\private-files`,
		"SESSION_SECRET": strings.Repeat("s", 48), "OTP_PEPPER": strings.Repeat("p", 48),
		"TOTP_ENCRYPTION_KEY": productionKey(), "EMAIL_PROVIDER": "ses", "AWS_REGION": "ap-south-1", "SES_FROM": "noreply@varyaa.com",
		"PAYMENT_PROVIDER": "simulator",
	}
	if _, err = config.LoadFrom(envWith(prod)); err == nil || !strings.Contains(err.Error(), "razorpay") {
		t.Fatalf("simulator production %v", err)
	}
	prod["PAYMENT_PROVIDER"] = "razorpay"
	prod["PAYMENT_MODE"] = "live"
	if _, err = config.LoadFrom(envWith(prod)); err == nil {
		t.Fatal("missing razorpay credentials accepted")
	}
	prod["RAZORPAY_KEY_ID"] = "rzp_test_merchantkey"
	prod["RAZORPAY_KEY_SECRET"] = "production-key-secret-value"
	prod["RAZORPAY_WEBHOOK_SECRET"] = "production-webhook-secret"
	prod["RAZORPAY_ACCOUNT_ID"] = "acc_MerchantAccount1"
	if _, err = config.LoadFrom(envWith(prod)); err == nil || !strings.Contains(err.Error(), "live") {
		t.Fatalf("test key in live mode %v", err)
	}
	prod["RAZORPAY_HTTP"] = "enabled"
	prod["APP_ENV"] = "development"
	prod["EMAIL_PROVIDER"] = "mailpit"
	prod["SMTP_HOST"] = "127.0.0.1"
	prod["SMTP_PORT"] = "1025"
	prod["SMTP_FROM"] = "noreply@localhost"
	prod["DATABASE_URL"] = "postgresql://varyaa:varyaa_local@localhost:5432/varyaa"
	prod["WEB_ORIGIN"] = "http://localhost:5173"
	prod["SESSION_SECRET"] = strings.Repeat("s", 32)
	prod["OTP_PEPPER"] = strings.Repeat("p", 32)
	prod["TOTP_ENCRYPTION_KEY"] = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if _, err = config.LoadFrom(envWith(prod)); err == nil || !strings.Contains(err.Error(), "RAZORPAY_HTTP") {
		t.Fatalf("local razorpay network %v", err)
	}
}

func TestDevelopmentRejectsSimulatedEmail(t *testing.T) {
	env := devEnv()
	env["EMAIL_PROVIDER"] = "memory"
	if _, err := config.LoadFrom(envWith(env)); err == nil {
		t.Fatal("expected development memory email to be rejected")
	}
	env["EMAIL_PROVIDER"] = "ses"
	if _, err := config.LoadFrom(envWith(env)); err == nil {
		t.Fatal("expected development SES to be rejected")
	}
}
