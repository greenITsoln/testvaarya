//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"varyaa/api/internal/finance"
)

func TestQuoteFinance(t *testing.T) {
	env, _ := startCompany(t)
	ensureBands(t)
	if err := finance.InstallLocalFixture(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	if err := finance.InstallLocalFixture(context.Background(), testPool, "production"); err == nil {
		t.Fatal("production fixture accepted")
	}
	email := "quote-" + slug(t.Name()) + "@example.com"
	owner := registerCompany(t, env, email, "Quote Co")
	other := registerCompany(t, env, "quote-other-"+slug(t.Name())+"@example.com", "Other Quote")
	companyID := companyIDOf(t, owner)
	base := "/api/v1/companies/" + companyID
	low, high := bandIDs(t)
	occasion := insertOccasion(t, "P11 Diwali "+slug(t.Name()), "2000-01-01")
	created := createCampaign(t, owner, base, `{"occasionId":"`+occasion+`","name":"Billing launch"}`, "p11-create-"+slug(t.Name()))
	id := created["id"].(string)
	ids := addRecipients(t, owner, base, low, high)
	version := int(created["version"].(float64))
	status, saved, raw := owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":`+jsonIDs(ids[:9])+`}`, true)
	if status != http.StatusOK {
		t.Fatalf("participants %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if status, _, raw = doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"none","totalPaise":1}`, "p11-nine-"+slug(t.Name())); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "at least 10") {
		t.Fatalf("nine submit %d %s", status, raw)
	}
	status, saved, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":`+jsonIDs(ids[:10])+`}`, true)
	if status != http.StatusOK {
		t.Fatalf("ten %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	insertProduct(t, "p11-low-a-"+slug(t.Name()), low, true, true)
	insertProduct(t, "p11-low-b-"+slug(t.Name()), low, true, true)
	highA := insertProduct(t, "p11-high-a-"+slug(t.Name()), high, true, true)
	insertProduct(t, "p11-high-b-"+slug(t.Name()), high, true, true)
	if status, _, raw = doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"none"}`, "p11-bill-"+slug(t.Name())); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "billing") {
		t.Fatalf("missing billing %d %s", status, raw)
	}
	fresh(t, env, owner)
	status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/billing", `{"version":`+fmt.Sprint(version)+`,"legalName":"Quote Billing","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","gstin":"BAD"}`, true)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("gstin %d %s", status, raw)
	}
	status, bill, raw := owner.do(http.MethodPut, base+"/campaigns/"+id+"/billing", `{"version":`+fmt.Sprint(version)+`,"legalName":"Quote Billing","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","gstin":"09ABCDE1234F1Z5","poNumber":"PO-11"}`, true)
	if status != http.StatusOK || bill["gstin"] != "09ABCDE1234F1Z5" {
		t.Fatalf("billing %d %s", status, raw)
	}
	version++
	if _, err := testPool.Exec(context.Background(), `UPDATE platform_settings SET value = '{"profile":"unconfigured","version":1,"taxPolicy":"pending","rounding":"half_up","supplier":{"legalName":"","address":"","gstin":"","pan":""}}'::jsonb WHERE key = 'commercial_pricing'`); err != nil {
		t.Fatal(err)
	}
	if status, preview, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/billing-preview", "", false); status != http.StatusOK || preview["breakdown"].(map[string]any)["commercialReady"] != false || preview["breakdown"].(map[string]any)["configurationCode"] != "pricing_configuration_required" {
		t.Fatalf("missing pricing preview %#v %s", preview, raw)
	}
	if status, _, raw = doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"x","totalPaise":1}`, "p11-price-"+slug(t.Name())); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "pricing_configuration_required") {
		t.Fatalf("missing pricing submit %d %s", status, raw)
	}
	if err := finance.InstallLocalFixture(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	status, preview, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/billing-preview", "", false)
	if status != http.StatusOK {
		t.Fatalf("preview %d %s", status, raw)
	}
	breakdown := preview["breakdown"].(map[string]any)
	if breakdown["giftSubtotalPaise"].(float64) != 1_700_000 || breakdown["deliveryPaise"].(float64) != 100_000 || breakdown["taxPaise"].(float64) != 324_000 || breakdown["totalPaise"].(float64) != 2_124_000 {
		t.Fatalf("fixture total %#v", breakdown)
	}
	if preview["copy"] != "No platform fee. You pay for the gifts, delivery and GST, all shown upfront in your quote." {
		t.Fatalf("copy %#v", preview["copy"])
	}
	revision := breakdown["revision"].(string)
	if _, err := testPool.Exec(context.Background(), `UPDATE products SET campaign_price_paise = 180000 WHERE id = $1::uuid`, highA); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"`+revision+`","totalPaise":1}`, "p11-stale-"+slug(t.Name())); status != http.StatusConflict || !strings.Contains(raw, "calculation_conflict") {
		t.Fatalf("stale price %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE products SET campaign_price_paise = 250000 WHERE id = $1::uuid`, highA); err != nil {
		t.Fatal(err)
	}
	status, preview, _ = owner.do(http.MethodGet, base+"/campaigns/"+id+"/billing-preview", "", false)
	revision = preview["breakdown"].(map[string]any)["revision"].(string)
	var quotesBefore int
	_ = testPool.QueryRow(context.Background(), `SELECT count(*) FROM quotations WHERE campaign_id = $1::uuid`, id).Scan(&quotesBefore)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	keys := []string{fmt.Sprintf("p11-race-%s-0", slug(t.Name())), fmt.Sprintf("p11-race-%s-1", slug(t.Name()))}
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			code, _, _ := doKey(t, cloneClient(owner), http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"`+revision+`","totalPaise":1}`, keys[i])
			codes[i] = code
		}(i)
	}
	wg.Wait()
	if !((codes[0] == http.StatusCreated && codes[1] == http.StatusConflict) || (codes[1] == http.StatusCreated && codes[0] == http.StatusConflict)) {
		t.Fatalf("race %v", codes)
	}
	var quoteCount, alertCount int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM quotations WHERE campaign_id = $1::uuid`, id).Scan(&quoteCount); err != nil || quoteCount != 1 {
		t.Fatalf("quotes %d %v", quoteCount, err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM dashboard_alerts WHERE event_type = 'campaign.submitted' AND entity_id = $1`, id).Scan(&alertCount); err != nil || alertCount != 1 {
		t.Fatalf("alerts %d", alertCount)
	}
	status, quote, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/quotations", "", false)
	if status != http.StatusOK {
		t.Fatalf("list %d %s", status, raw)
	}
	first := quote["quotations"].([]any)[0].(map[string]any)
	quoteID := first["id"].(string)
	if first["totalPaise"].(float64) != 2_124_000 || !strings.HasPrefix(first["reference"].(string), "QTE-") || first["effectiveStatus"] != "issued" {
		t.Fatalf("quote %#v", first)
	}
	issued := first["issuedAt"].(string)
	expires := first["expiresAt"].(string)
	issuedAt, err := time.Parse(time.RFC3339, issued)
	if err != nil {
		t.Fatal(err)
	}
	expiresAt, err := time.Parse(time.RFC3339, expires)
	if err != nil || !expiresAt.Equal(issuedAt.Add(15*24*time.Hour)) {
		t.Fatalf("validity %s %s", issued, expires)
	}
	winner := keys[0]
	if codes[1] == http.StatusCreated {
		winner = keys[1]
	}
	status, again, _ := doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"`+revision+`","totalPaise":1}`, winner)
	if status != http.StatusCreated || again["id"] != quoteID {
		t.Fatalf("replay %d %#v", status, again["id"])
	}
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM dashboard_alerts WHERE event_type = 'campaign.submitted' AND entity_id = $1`, id).Scan(&alertCount); err != nil || alertCount != 1 {
		t.Fatal("duplicate alert")
	}
	if status, _, raw = doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"other"}`, winner); status != http.StatusConflict || !strings.Contains(raw, "idempotency_conflict") {
		t.Fatalf("conflict key %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE products SET campaign_price_paise = 999, active = false WHERE id = $1::uuid`, highA); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE companies SET billing_legal_name = 'Changed Co' WHERE id = $1::uuid`, companyID); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE recipients SET name = 'Renamed', band_id = $2::uuid WHERE id = $1::uuid`, ids[0], high); err != nil {
		t.Fatal(err)
	}
	status, stored, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/quotations/"+quoteID, "", false)
	if status != http.StatusOK || stored["totalPaise"].(float64) != 2_124_000 || stored["billing"].(map[string]any)["legalName"] != "Quote Billing" {
		t.Fatalf("snapshot %d %#v %s", status, stored["billing"], raw)
	}
	var frozen int64
	if err := testPool.QueryRow(context.Background(), `SELECT campaign_price_paise FROM quotation_products WHERE quotation_id = $1::uuid AND product_id = $2::uuid`, quoteID, highA).Scan(&frozen); err != nil || frozen == 999 {
		t.Fatalf("frozen price %d %v", frozen, err)
	}
	link := stored["financePath"].(string)
	token := strings.TrimPrefix(link, "/pay/")
	public := env.client(t)
	if status, financeView, raw := public.do(http.MethodGet, "/api/v1/finance/"+token, "", false); status != http.StatusOK || financeView["totalPaise"].(float64) != 2_124_000 || strings.Contains(raw, "person") || strings.Contains(raw, "@") {
		t.Fatalf("finance %d %s", status, raw)
	}
	if status, _, _ := public.do(http.MethodGet, base+"/campaigns/"+id, "", false); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("finance session %d", status)
	}
	if status, _, _ := other.do(http.MethodGet, base+"/campaigns/"+id+"/quotations/"+quoteID, "", false); status != http.StatusNotFound {
		t.Fatalf("cross quote %d", status)
	}
	pdfStatus, pdfBody := pdfGet(t, owner, base+"/campaigns/"+id+"/quotations/"+quoteID+"/pdf")
	if pdfStatus != http.StatusOK || (!strings.Contains(pdfBody, "QTE-") && !strings.Contains(pdfBody, utf16("QTE-"))) || strings.Contains(pdfBody, "person00") {
		t.Fatalf("pdf %d", pdfStatus)
	}
	if _, err := testPool.Exec(context.Background(), `INSERT INTO payment_operations (quotation_id, company_id, status) VALUES ($1::uuid, $2::uuid, 'pending')`, quoteID, companyID); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+id+"/return-to-draft", `{"version":`+fmt.Sprint(version+1)+`,"confirm":true}`, true); status != http.StatusConflict || !strings.Contains(raw, "payment_in_flight") {
		t.Fatalf("inflight %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `DELETE FROM payment_operations WHERE quotation_id = $1::uuid`, quoteID); err != nil {
		t.Fatal(err)
	}
	env.clock.Advance(15*24*time.Hour - time.Millisecond)
	if status, live, _ := public.do(http.MethodGet, "/api/v1/finance/"+token, "", false); status != http.StatusOK || live["effectiveStatus"] != "issued" {
		t.Fatalf("before expiry %#v", live)
	}
	env.clock.Advance(time.Millisecond)
	if status, expired, raw := public.do(http.MethodGet, "/api/v1/finance/"+token, "", false); status != http.StatusOK || expired["effectiveStatus"] != "expired" || expired["payable"] != false {
		t.Fatalf("expiry %d %#v %s", status, expired, raw)
	}
	owner = env.client(t)
	login(t, env, owner, email)
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+id+"/return-to-draft", `{"version":`+fmt.Sprint(version+1)+`,"confirm":true}`, true); status != http.StatusOK {
		t.Fatalf("edit %d %s", status, raw)
	}
	if status, dead, _ := public.do(http.MethodGet, "/api/v1/finance/"+token, "", false); status != http.StatusOK || (dead["effectiveStatus"] != "expired" && dead["effectiveStatus"] != "revoked") {
		t.Fatalf("revoked %#v", dead)
	}
	var rows int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM quotations WHERE campaign_id = $1::uuid`, id).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("history %d", rows)
	}
	_ = quotesBefore
}

func pdfGet(t *testing.T, client *apiClient, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, client.base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range client.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func utf16(value string) string {
	out := make([]byte, 0, len(value)*2)
	for i := 0; i < len(value); i++ {
		out = append(out, 0, value[i])
	}
	return string(out)
}
