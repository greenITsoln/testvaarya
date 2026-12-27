//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// forbiddenRecipientJSONKeys are object keys that must not appear in employee-facing JSON.
func forbiddenRecipientJSONKeys(key string) (reason string, ok bool) {
	lower := strings.ToLower(strings.TrimSpace(key))
	switch {
	case lower == "":
		return "", false
	case strings.Contains(lower, "paise"):
		return "paise field", true
	case strings.Contains(lower, "procurement"):
		return "procurement field", true
	case strings.Contains(lower, "vendor"):
		return "vendor field", true
	case strings.Contains(lower, "gst"):
		return "gst field", true
	case strings.Contains(lower, "budget"):
		return "budget field", true
	case strings.Contains(lower, "entitlement"):
		return "entitlement field", true
	case strings.Contains(lower, "subtotal"):
		return "subtotal field", true
	case strings.Contains(lower, "taxable"):
		return "taxable field", true
	case strings.Contains(lower, "tax"):
		return "tax field", true
	case strings.Contains(lower, "hsn"):
		return "hsn field", true
	case lower == "sku" || strings.HasSuffix(lower, "sku"):
		return "sku field", true
	case strings.Contains(lower, "price"):
		return "price field", true
	case strings.Contains(lower, "cost"):
		return "cost field", true
	default:
		return "", false
	}
}

func findRecipientFinancialLeakValue(value any, path string) string {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			p := path + "." + key
			if reason, bad := forbiddenRecipientJSONKeys(key); bad {
				return fmt.Sprintf("%s: %s (key %q)", strings.TrimPrefix(p, "."), reason, key)
			}
			if hit := findRecipientFinancialLeakValue(child, p); hit != "" {
				return hit
			}
		}
	case []any:
		for i, child := range v {
			if hit := findRecipientFinancialLeakValue(child, fmt.Sprintf("%s[%d]", path, i)); hit != "" {
				return hit
			}
		}
	}
	return ""
}

func findRecipientFinancialLeak(raw string) string {
	var payload any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return "invalid json: " + err.Error()
	}
	return findRecipientFinancialLeakValue(payload, "")
}

func assertNoRecipientFinancialLeak(t *testing.T, raw string) {
	t.Helper()
	if hit := findRecipientFinancialLeak(raw); hit != "" {
		t.Fatalf("employee financial leakage: %s", hit)
	}
}