//go:build integration

package integration

import (
	"strings"
	"testing"
)

func TestRecipientFinancialLeakDetector(t *testing.T) {
	t.Run("allows phone greeting and identifiers", func(t *testing.T) {
		sample := `{"campaign":{"greeting":"Thank you for being part of the team.","prefill":{"phone":"9000001000","name":"Person 0"}},"gifts":[{"id":"550e8400-e29b-41d4-a716-446655440000","name":"Caprice mug"}]}`
		if hit := findRecipientFinancialLeak(sample); hit != "" {
			t.Fatalf("false positive: %s", hit)
		}
		if !strings.Contains(strings.ToLower(sample), "price") {
			t.Fatal("legacy substring check no longer illustrates the old false-positive pattern")
		}
	})

	t.Run("rejects financial keys", func(t *testing.T) {
		cases := map[string]string{
			"paise":       `{"entitlementPaise":1}`,
			"price":       `{"campaignPricePaise":100}`,
			"vendor":      `{"vendorSku":"X"}`,
			"gst":         `{"gstRateBps":1800}`,
			"procurement": `{"procurementCostPaise":1}`,
			"nested":      `{"gifts":[{"meta":{"unitCostPaise":1}}]}`,
		}
		for name, raw := range cases {
			if hit := findRecipientFinancialLeak(raw); hit == "" {
				t.Fatalf("%s: expected leakage detection", name)
			}
		}
	})
}