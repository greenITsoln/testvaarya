package finance

import (
	"strings"
	"testing"
)

func containsText(pdf, value string) bool {
	if strings.Contains(pdf, value) || strings.Contains(pdf, utf16BE(value)) {
		return true
	}
	return false
}

func utf16BE(value string) string {
	out := make([]byte, 0, len(value)*2)
	for _, r := range value {
		if r > 0xFFFF {
			continue
		}
		out = append(out, byte(r>>8), byte(r))
	}
	return string(out)
}

func TestQuotationPDF(t *testing.T) {
	doc := Document{
		Draft: true, Supplier: LocalFixturePricing().Supplier,
		Billing:     Billing{LegalName: "North Billing", Line1: "1 Road", City: "Lucknow", State: "Uttar Pradesh", PIN: "226010", GSTIN: "09ABCDE1234F1Z5", PONumber: "PO-1"},
		CompanyName: "North", CampaignRef: "VRY-2031-001", CampaignName: "Diwali", Reference: "QTE-2031-001", Version: 1,
		IssuedLabel: "1 Jan 2031", ExpiresLabel: "16 Jan 2031", RecipientCount: 10,
		Bands:        []BandLine{{Label: "INR 1500", Count: 8, Amount: 1_200_000}, {Label: "INR 2500", Count: 2, Amount: 500_000}},
		GiftSubtotal: 1_700_000, Delivery: 100_000, TaxLabel: "Illustrative test GST", Tax: 324_000, Total: 2_124_000,
		DeliveryMode: "individual",
		Notes:        []string{"This document is not a tax invoice."},
	}
	for i := 0; i < 40; i++ {
		doc.Notes = append(doc.Notes, "Commercial delivery and GST rules remain pending client approval.")
	}
	body, pages, err := Render(doc)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !containsText(text, "DRAFT") || !containsText(text, "not a tax invoice") || !containsText(text, "QTE-2031-001") {
		t.Fatalf("missing quotation text draft=%v invoice=%v ref=%v pdf=%v", containsText(text, "DRAFT"), containsText(text, "not a tax invoice"), containsText(text, "QTE-2031-001"), strings.HasPrefix(text, "%PDF"))
	}
	if !containsText(text, "21,240.00") || (!strings.Contains(text, "20B9") && !containsText(text, "₹")) {
		t.Fatal("missing INR amount")
	}
	if strings.Contains(strings.ToLower(text), "procurement") || containsText(text, "person01@example.com") || strings.Contains(strings.ToLower(text), "vendor") {
		t.Fatal("private or procurement text")
	}
	if pages < 2 {
		t.Fatalf("pages %d", pages)
	}
	issued := doc
	issued.Draft = false
	issued.PaymentURL = "http://127.0.0.1/pay/example"
	issued.Notes = nil
	body, _, err = Render(issued)
	if err != nil || containsText(string(body), "DRAFT") || !containsText(string(body), "Quotation / Order Summary") {
		t.Fatal("issued pdf")
	}
}
