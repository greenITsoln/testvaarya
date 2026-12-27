package finance

import (
	"testing"

	"varyaa/api/internal/files"
)

func TestNormalizeInvoiceNumber(t *testing.T) {
	display, norm := normalizeInvoiceNumber("  inv-2026 / 01  ")
	if display != "inv-2026 / 01" || norm != "INV202601" {
		t.Fatalf("got %q %q", display, norm)
	}
	if _, norm := normalizeInvoiceNumber("   "); norm != "" {
		t.Fatal("expected empty normalized")
	}
}

func TestSniffPDF(t *testing.T) {
	if !files.SniffPDF([]byte("%PDF-1.4\n")) {
		t.Fatal("expected pdf")
	}
	if files.SniffPDF([]byte("not pdf")) {
		t.Fatal("expected reject")
	}
}

func TestCampaignPaymentStatus(t *testing.T) {
	if campaignPaymentStatus(2_124_000, 0) != "paid" {
		t.Fatal("paid")
	}
	if campaignPaymentStatus(2_124_000, 100) != "partial" {
		t.Fatal("partial")
	}
	if campaignPaymentStatus(0, 100) != "awaiting_payment" {
		t.Fatal("awaiting")
	}
}