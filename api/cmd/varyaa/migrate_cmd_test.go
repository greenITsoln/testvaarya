package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"varyaa/api/internal/config"
)

func TestProductionMigrateSkipsFileRootValidation(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("PORT", "8080")
	t.Setenv("DATABASE_URL", "postgresql://app:secret@db.internal:5432/varyaa")
	t.Setenv("WEB_ORIGIN", "https://varyaa.com")
	t.Setenv("PUBLIC_API_ORIGIN", "https://api.varyaa.com")
	t.Setenv("FILE_ROOT", `var\files`)
	t.Setenv("SESSION_SECRET", strings.Repeat("s", 48))
	t.Setenv("OTP_PEPPER", strings.Repeat("p", 48))
	t.Setenv("TOTP_ENCRYPTION_KEY", productionKey())
	t.Setenv("EMAIL_PROVIDER", "ses")
	t.Setenv("AWS_REGION", "ap-south-1")
	t.Setenv("SES_FROM", "noreply@varyaa.com")
	t.Setenv("PAYMENT_PROVIDER", "razorpay")
	t.Setenv("PAYMENT_MODE", "live")
	t.Setenv("RAZORPAY_KEY_ID", "rzp_live_merchantkey")
	t.Setenv("RAZORPAY_KEY_SECRET", "production-key-secret-value")
	t.Setenv("RAZORPAY_WEBHOOK_SECRET", "production-webhook-secret")
	t.Setenv("RAZORPAY_ACCOUNT_ID", "acc_MerchantAccount1")

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateRuntime(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("runtime should reject relative FILE_ROOT, got %v", err)
	}
	if err := cfg.ValidateMigrate(); err != nil {
		t.Fatalf("migrate validation should pass with DATABASE_URL only, got %v", err)
	}
	_ = os.Getenv
	_ = filepath.Clean
}

func productionKey() string {
	return "MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY="
}