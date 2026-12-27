//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
)

var minimalPDF = []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")

func TestTaxInvoiceUploadAndAccess(t *testing.T) {
	env, owner, base, campaignID, _, _ := liveCampaign(t, "inv")
	companyID := companyIDOf(t, owner)
	promoteAdmin(t, companyID)
	admin := owner
	fresh(t, env, admin)
	if status, _, raw := uploadInvoice(admin, campaignID, "INV-EARLY", "2026-01-02", minimalPDF); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "selection_not_closed") {
		t.Fatalf("early upload %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET selection_deadline = now() - interval '1 hour' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	status, closed, raw := admin.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/close", `{}`, true)
	if status != http.StatusOK {
		t.Fatalf("close %d %s", status, raw)
	}
	_ = closed
	if status, _, raw = uploadInvoice(admin, campaignID, "", "2026-01-02", minimalPDF); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "invoice number") {
		t.Fatalf("missing number %d %s", status, raw)
	}
	if status, _, raw = uploadInvoice(admin, campaignID, "INV-A", "2026-01-02", []byte("plain")); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "PDF") {
		t.Fatalf("invalid pdf %d %s", status, raw)
	}
	status, first, raw := uploadInvoice(admin, campaignID, "INV-A", "2026-01-02", minimalPDF)
	if status != http.StatusCreated || first["invoiceNumber"] != "INV-A" {
		t.Fatalf("upload %#v %s", first, raw)
	}
	if scalar(t, `SELECT count(*) FROM dashboard_alerts WHERE event_type='invoice.ready' AND entity_id=$1`, first["id"]) != 1 {
		t.Fatal("invoice ready alert")
	}
	if status, _, raw = uploadInvoice(admin, campaignID, "inv-a", "2026-01-03", minimalPDF); status != http.StatusConflict || !strings.Contains(raw, "duplicate") {
		t.Fatalf("duplicate %d %s", status, raw)
	}
	secondPDF := append([]byte(nil), minimalPDF...)
	secondPDF = append(secondPDF, ' ')
	if status, _, raw = uploadInvoice(admin, campaignID, "INV-B", "2026-01-04", secondPDF); status != http.StatusCreated {
		t.Fatalf("second invoice %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM tax_invoices WHERE campaign_id=$1::uuid`, campaignID) != 2 {
		t.Fatal("expected two invoices")
	}
	status, report, raw := owner.do(http.MethodGet, base+"/finance/reports", "", false)
	if status != http.StatusOK || len(report["campaigns"].([]any)) < 1 {
		t.Fatalf("company report %d %s", status, raw)
	}
	row := report["campaigns"].([]any)[0].(map[string]any)
	if row["invoiceReady"] != true || row["paidPaise"].(float64) != 2_124_000 {
		t.Fatalf("report row %#v", row)
	}
	payments := row["payments"].([]any)
	if len(payments) != 1 || payments[0].(map[string]any)["purpose"] != "initial" {
		t.Fatalf("payments %#v", payments)
	}
	invID := first["id"].(string)
	status, pdfBody := pdfGet(t, owner, base+"/invoices/"+invID+"/pdf")
	if status != http.StatusOK || !strings.Contains(pdfBody, "%PDF") {
		t.Fatalf("company pdf %d", status)
	}
	other := registerCompany(t, env, "invoice-other-"+slug(t.Name())+"@example.com", "Other Co")
	otherID := companyIDOf(t, other)
	if status, _, _ = other.do(http.MethodGet, "/api/v1/companies/"+otherID+"/invoices/"+invID+"/pdf", "", false); status != http.StatusNotFound {
		t.Fatalf("cross company %d", status)
	}
	status, page, raw := admin.do(http.MethodGet, "/api/v1/admin/finance/campaigns?paidNoInvoice=1&campaignId="+campaignID, "", false)
	if status != http.StatusOK {
		t.Fatalf("admin finance %d %s", status, raw)
	}
	items, ok := page["items"].([]any)
	if !ok {
		t.Fatalf("admin items %#v", page["items"])
	}
	if len(items) != 0 {
		t.Fatalf("uploaded campaign still listed as paid without invoice: %#v", items)
	}
	status, allPaid, raw := admin.do(http.MethodGet, "/api/v1/admin/finance/campaigns?paidNoInvoice=1", "", false)
	if status != http.StatusOK {
		t.Fatalf("admin finance all %d %s", status, raw)
	}
	for _, item := range allPaid["items"].([]any) {
		row := item.(map[string]any)
		if row["campaignId"] == campaignID {
			t.Fatalf("uploaded campaign %s still in global paid-no-invoice list", campaignID)
		}
	}
	_ = env
}

func TestTaxInvoiceConcurrentDuplicate(t *testing.T) {
	env, owner, _, campaignID, _, _ := liveCampaign(t, "inv-race")
	companyID := companyIDOf(t, owner)
	promoteAdmin(t, companyID)
	fresh(t, env, owner)
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET selection_deadline = now() - interval '2 hour' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	if status, _, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/close", `{}`, true); status != http.StatusOK {
		t.Fatalf("close %d %s", status, raw)
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status, _, _ := uploadInvoice(cloneClient(owner), campaignID, "RACE-99", "2026-02-01", minimalPDF)
			codes[i] = status
		}(i)
	}
	wg.Wait()
	if !((codes[0] == http.StatusCreated && codes[1] == http.StatusConflict) || (codes[1] == http.StatusCreated && codes[0] == http.StatusConflict)) {
		t.Fatalf("race codes %v", codes)
	}
	if scalar(t, `SELECT count(*) FROM tax_invoices WHERE invoice_number_normalized='RACE99'`) != 1 {
		t.Fatal("duplicate rows")
	}
	_ = env
}

func uploadInvoice(client *apiClient, campaignID, number, date string, body []byte) (int, map[string]any, string) {
	client.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("invoiceNumber", number)
	_ = w.WriteField("invoiceDate", date)
	part, err := w.CreatePart(map[string][]string{
		"Content-Disposition": {`form-data; name="file"; filename="invoice.pdf"`},
		"Content-Type":        {"application/pdf"},
	})
	if err != nil {
		client.t.Fatal(err)
	}
	if _, err = part.Write(body); err != nil {
		client.t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		client.t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, client.base+"/api/v1/admin/campaigns/"+campaignID+"/invoices", &buf)
	if err != nil {
		client.t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", "http://127.0.0.1:5199")
	if client.csrf != "" {
		req.Header.Set("X-CSRF-Token", client.csrf)
	}
	for name, value := range client.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		client.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return res.StatusCode, payload, string(raw)
}