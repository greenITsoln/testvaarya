//go:build integration

package integration

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminOrderExportsAndProcurement(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, _, _ := liveCampaign(t, "export")
	companyID := companyIDOf(t, owner)
	promoteAdmin(t, companyID)
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	product := insertPoolProduct(t, quoteID, band, amount, "physical", "Export gift "+slug(t.Name()))
	recipient := signRecipient(t, env, email)
	body := confirmBody(product, "", "Export lane", "226010")
	status, order, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusCreated {
		t.Fatalf("confirm %d %s", status, raw)
	}
	orderID := order["id"].(string)
	status, _, csv := owner.do(http.MethodGet, "/api/v1/admin/orders/export.csv?companyId="+companyID, "", false)
	if status != http.StatusOK || !strings.Contains(csv, "Campaign ID") || !strings.Contains(csv, "12 Residency") || !strings.Contains(csv, "226010") {
		t.Fatalf("admin csv %d missing columns or address %q", status, csv[:min(200, len(csv))])
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+orderID+"/status", `{"status":"packed","note":"pack"}`, true)
	if status != http.StatusOK {
		t.Fatalf("pack %d %s", status, raw)
	}
	status, _, packing := owner.do(http.MethodGet, "/api/v1/admin/orders/packing.pdf?companyId="+companyID+"&skipSelected=true", "", false)
	if status != http.StatusOK || !strings.HasPrefix(packing, "%PDF") {
		t.Fatalf("packing pdf %d", status)
	}
	status, _, labels := owner.do(http.MethodGet, "/api/v1/admin/orders/labels.pdf?companyId="+companyID, "", false)
	if status != http.StatusOK || !strings.HasPrefix(labels, "%PDF") {
		t.Fatalf("labels pdf %d", status)
	}
	status, summary, raw := owner.do(http.MethodGet, "/api/v1/admin/orders/procurement-summary?companyId="+companyID, "", false)
	if status != http.StatusOK {
		t.Fatalf("procurement %d %s", status, raw)
	}
	lines := summary["lines"].([]any)
	if len(lines) != 1 || lines[0].(map[string]any)["quantity"].(float64) != 1 {
		t.Fatalf("procurement qty %#v", lines)
	}
	if strings.Contains(strings.ToLower(raw), "procurement_cost") {
		t.Fatal("procurement json leaked column name")
	}
	foreign := registerCompany(t, env, "export-foreign-"+slug(t.Name())+"@example.com", "Foreign Export")
	if status, _, raw = foreign.do(http.MethodGet, "/api/v1/admin/orders/export.csv", "", false); status != http.StatusForbidden {
		t.Fatalf("company export %d %s", status, raw)
	}
	_, _, hrCSV := owner.do(http.MethodGet, base+"/recipient-export.csv", "", false)
	if strings.Contains(hrCSV, "Export lane") || strings.Contains(hrCSV, "12 Residency") {
		t.Fatalf("hr export leaked private delivery fields")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}