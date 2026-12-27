package selection

import "testing"

func TestExportWhereSkipsSelected(t *testing.T) {
	sql, _ := exportWhere(AdminExportQuery{SkipSelected: true, Status: "packed"})
	if sql == "" || !contains(sql, "<> 'selected'") {
		t.Fatalf("skip selected missing %q", sql)
	}
}

func TestDeliveryModeLabel(t *testing.T) {
	if deliveryModeLabel("digital") != "Digital" || deliveryModeLabel("office") != "Office" {
		t.Fatal("delivery labels")
	}
}

func contains(haystack, needle string) bool {
	return len(needle) > 0 && (haystack == needle || len(haystack) >= len(needle) && stringIndex(haystack, needle) >= 0)
}

func stringIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}