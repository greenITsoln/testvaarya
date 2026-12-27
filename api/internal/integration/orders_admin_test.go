//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"varyaa/api/internal/selection"
)

func TestAdminOrdersListBulkAndFailedDelivery(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, _, _ := liveCampaign(t, "orders")
	companyID := companyIDOf(t, owner)
	promoteAdmin(t, companyID)
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	product := insertPoolProduct(t, quoteID, band, amount, "physical", "Orders "+slug(t.Name()))
	recipient := signRecipient(t, env, email)
	body := confirmBody(product, "", "Near gate", "226010")
	status, order, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusCreated {
		t.Fatalf("confirm %d %s", status, raw)
	}
	orderID := order["id"].(string)
	marker := "Orders " + slug(t.Name())
	unusedCampaign := "00000000-0000-4000-8000-00000000a18a"
	status, scoped, raw := owner.do(http.MethodGet, "/api/v1/admin/orders?companyId="+companyID+"&campaignId="+campaignID, "", false)
	if status != http.StatusOK || scoped["total"].(float64) < 1 {
		t.Fatalf("campaign filter %d %#v %s", status, scoped["total"], raw)
	}
	status, none, raw := owner.do(http.MethodGet, "/api/v1/admin/orders?companyId="+companyID+"&campaignId="+unusedCampaign, "", false)
	if status != http.StatusOK || none["total"].(float64) != 0 {
		t.Fatalf("other campaign %d %#v %s", status, none["total"], raw)
	}
	status, cleared, raw := owner.do(http.MethodGet, "/api/v1/admin/orders?companyId="+companyID, "", false)
	if status != http.StatusOK || cleared["total"].(float64) < scoped["total"].(float64) {
		t.Fatalf("cleared campaign filter %d %#v %s", status, cleared["total"], raw)
	}
	_, _, csvMatch := owner.do(http.MethodGet, "/api/v1/admin/orders/export.csv?companyId="+companyID+"&campaignId="+campaignID, "", false)
	_, _, csvNone := owner.do(http.MethodGet, "/api/v1/admin/orders/export.csv?companyId="+companyID+"&campaignId="+unusedCampaign, "", false)
	_, _, csvCleared := owner.do(http.MethodGet, "/api/v1/admin/orders/export.csv?companyId="+companyID, "", false)
	if !strings.Contains(csvMatch, marker) || strings.Contains(csvNone, marker) || !strings.Contains(csvCleared, marker) {
		t.Fatal("order export did not follow the campaign filter")
	}
	reference := order["reference"].(string)
	status, _, labels := owner.do(http.MethodGet, "/api/v1/admin/orders/labels.pdf?companyId="+companyID+"&campaignId="+campaignID, "", false)
	matchedText := selection.PDFPlainText([]byte(labels))
	if status != http.StatusOK || !strings.HasPrefix(labels, "%PDF") || !strings.Contains(matchedText, reference) {
		t.Fatalf("matching labels %d %q", status, matchedText)
	}
	status, _, labels = owner.do(http.MethodGet, "/api/v1/admin/orders/labels.pdf?companyId="+companyID+"&campaignId="+unusedCampaign, "", false)
	emptyText := selection.PDFPlainText([]byte(labels))
	if status != http.StatusOK || !strings.Contains(emptyText, "No orders matched these filters.") || strings.Contains(emptyText, reference) {
		t.Fatalf("filtered labels %d %q", status, emptyText)
	}
	status, page, raw := owner.do(http.MethodGet, "/api/v1/admin/orders?companyId="+companyID+"&q="+order["reference"].(string), "", false)
	if status != http.StatusOK || page["total"].(float64) < 1 {
		t.Fatalf("list %d %#v %s", status, page["total"], raw)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/bulk-status", fmt.Sprintf(`{"orderIds":["%s"],"status":"packed","note":"bulk pack","idempotencyKey":"bulk-%s"}`, orderID, slug(t.Name())), true)
	if status != http.StatusOK {
		t.Fatalf("bulk %d %s", status, raw)
	}
	status, updated, raw := owner.do(http.MethodPost, "/api/v1/admin/orders/"+orderID+"/status", `{"status":"delivered","note":"handed over"}`, true)
	if status != http.StatusOK || updated["status"] != "delivered" {
		t.Fatalf("delivered %d %#v %s", status, updated["status"], raw)
	}
	var delivered string
	if err := testPool.QueryRow(context.Background(), `SELECT delivered_at::text FROM gift_orders WHERE id=$1::uuid`, orderID).Scan(&delivered); err != nil || delivered == "" {
		t.Fatalf("delivered_at %s %v", delivered, err)
	}
	status, detail, raw := owner.do(http.MethodGet, "/api/v1/admin/orders/"+orderID, "", false)
	if status != http.StatusOK || len(detail["history"].([]any)) < 2 {
		t.Fatalf("detail history %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+orderID+"/delivery-attempts", `{"note":"not home"}`, true); status != http.StatusOK {
		t.Fatalf("attempt1 %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+orderID+"/delivery-attempts", `{"note":"still not home"}`, true); status != http.StatusOK {
		t.Fatalf("attempt2 %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM operational_exceptions WHERE campaign_id=$1::uuid AND kind=$2`, campaignID, "delivery_follow_up:"+orderID) != 1 {
		t.Fatal("hr follow-up missing")
	}
	status, part, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK {
		t.Fatal(raw)
	}
	var labelled bool
	for _, row := range part["participants"].([]any) {
		person := row.(map[string]any)
		if person["orderStatusLabel"] == "Delivered" {
			labelled = true
		}
	}
	if !labelled {
		t.Fatalf("hr order label missing %#v", part["participants"])
	}
	_, _, csv := owner.do(http.MethodGet, "/api/v1/companies/"+companyID+"/recipient-export.csv", "", false)
	if strings.Contains(csv, "Near gate") {
		t.Fatalf("private address leaked in export")
	}
	foreign := registerCompany(t, env, "foreign-"+slug(t.Name())+"@example.com", "Foreign Co")
	if status, _, raw = foreign.do(http.MethodGet, "/api/v1/admin/orders/"+orderID, "", false); status != http.StatusForbidden {
		t.Fatalf("company user admin api %d %s", status, raw)
	}
}
