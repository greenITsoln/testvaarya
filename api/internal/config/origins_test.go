package config_test

import (
	"strings"
	"testing"

	"varyaa/api/internal/config"
)

func TestProductionRejectsCrossDomainOrigins(t *testing.T) {
	prod := productionConfigMap()
	prod["FILE_ROOT"] = t.TempDir()
	prod["WEB_ORIGIN"] = "https://varyaa.com"
	prod["PUBLIC_API_ORIGIN"] = "https://api.evil.example"
	cfg, err := config.LoadFrom(envWith(prod))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateRuntime(); err == nil || !strings.Contains(err.Error(), "registrable domain") {
		t.Fatalf("expected registrable domain rejection, got %v", err)
	}
}

func TestStagingAllowsRazorpayTestMode(t *testing.T) {
	staging := productionConfigMap()
	staging["APP_ENV"] = "staging"
	staging["FILE_ROOT"] = t.TempDir()
	staging["PAYMENT_MODE"] = "test"
	staging["RAZORPAY_KEY_ID"] = "rzp_test_merchantkey"
	staging["RAZORPAY_HTTP"] = "enabled"
	cfg, err := config.LoadFrom(envWith(staging))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.RazorpayNetwork || cfg.PaymentMode != "test" {
		t.Fatalf("staging razorpay %#v", cfg)
	}
}

func TestProductionAllowsSameHostAPIPath(t *testing.T) {
	prod := productionConfigMap()
	prod["FILE_ROOT"] = t.TempDir()
	prod["WEB_ORIGIN"] = "https://varyaa.vercel.app"
	prod["PUBLIC_API_ORIGIN"] = "https://varyaa.vercel.app/api"
	cfg, err := config.LoadFrom(envWith(prod))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.ValidateRuntime(); err != nil {
		t.Fatalf("same-site /api routing: %v", err)
	}
}

func TestTrustedWebOriginsParsed(t *testing.T) {
	prod := productionConfigMap()
	prod["FILE_ROOT"] = t.TempDir()
	prod["TRUSTED_WEB_ORIGINS"] = "https://www.varyaa.com"
	cfg, err := config.LoadFrom(envWith(prod))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.TrustedWebOrigins) != 2 {
		t.Fatalf("trusted %#v", cfg.TrustedWebOrigins)
	}
}