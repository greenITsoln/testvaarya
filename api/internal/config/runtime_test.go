package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"varyaa/api/internal/config"
)

func TestProductionRuntimeRejectsLocalStorage(t *testing.T) {
	prod := productionConfigMap()
	cfg, err := config.LoadFrom(envWith(prod))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateRuntime(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative file root %v", err)
	}
}

func TestProductionRuntimeAcceptsWritableRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	prod := productionConfigMap()
	prod["FILE_ROOT"] = root
	cfg, err := config.LoadFrom(envWith(prod))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateRuntime(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		t.Fatalf("root %v %v", info, err)
	}
}

func TestProductionRuntimeRejectsMissingPublicAPI(t *testing.T) {
	prod := productionConfigMap()
	prod["FILE_ROOT"] = filepath.Join(t.TempDir(), "files")
	delete(prod, "PUBLIC_API_ORIGIN")
	_, err := config.LoadFrom(envWith(prod))
	if err == nil || !strings.Contains(err.Error(), "PUBLIC_API_ORIGIN") {
		t.Fatalf("load %v", err)
	}
}

func productionConfigMap() map[string]string {
	return map[string]string{
		"APP_ENV":             "production",
		"PORT":                "8080",
		"DATABASE_URL":        "postgresql://app:secret@db.internal:5432/varyaa",
		"WEB_ORIGIN":          "https://varyaa.com",
		"PUBLIC_API_ORIGIN":   "https://api.varyaa.com",
		"FILE_ROOT":           `var\files`,
		"SESSION_SECRET":      strings.Repeat("s", 48),
		"OTP_PEPPER":          strings.Repeat("p", 48),
		"TOTP_ENCRYPTION_KEY": productionKey(),
		"EMAIL_PROVIDER":      "ses",
		"AWS_REGION":          "ap-south-1",
		"SES_FROM":            "noreply@varyaa.com",
		"PAYMENT_PROVIDER":    "razorpay",
		"PAYMENT_MODE":        "live",
		"RAZORPAY_KEY_ID":     "rzp_live_merchantkey",
		"RAZORPAY_KEY_SECRET": "production-key-secret-value",
		"RAZORPAY_WEBHOOK_SECRET": "production-webhook-secret",
		"RAZORPAY_ACCOUNT_ID": "acc_MerchantAccount1",
	}
}