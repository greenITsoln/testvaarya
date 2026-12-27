//go:build integration

package integration

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"testing"
)

func TestPhase18CrossRoleJourney(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, _, _ := liveCampaign(t, "accept")
	companyID := companyIDOf(t, owner)
	foreign := registerCompany(t, env, "accept-other-"+slug(t.Name())+"@example.com", "Other Acceptance")

	before := recipientCount(t, companyID)
	csv := "employee_id,name,email,phone,budget_group,department,active,band,address_line_1,address_line_2,city,state,pin\nE18,Imported Colleague,import-" + slug(t.Name()) + "@example.com,9000018181,Crew,,yes,1500,,,,,\n"
	status, preview, raw := uploadRecipients(t, owner, companyID, "one.csv", []byte(csv))
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("import preview %d %s", status, raw)
	}
	batchID := preview["id"].(string)
	status, imported, raw := owner.do(http.MethodPost, base+"/recipient-imports/"+batchID+"/confirm", `{}`, true)
	if status != http.StatusOK || recipientCount(t, companyID) != before+1 {
		t.Fatalf("import confirm %d %#v %s", status, imported["imported"], raw)
	}
	if status, _, raw = foreign.do(http.MethodGet, base+"/recipient-imports/"+batchID, "", false); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Fatalf("cross company import %d %s", status, raw)
	}

	if status, _, raw = owner.do(http.MethodGet, "/api/v1/admin/orders?companyId="+companyID, "", false); status != http.StatusForbidden {
		t.Fatalf("hr admin orders %d %s", status, raw)
	}
	promoteAdmin(t, companyID)
	fresh(t, env, owner)

	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	var recipientID string
	if err := testPool.QueryRow(t.Context(), `SELECT id::text FROM recipients WHERE email_normalized=$1`, email).Scan(&recipientID); err != nil {
		t.Fatal(err)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark", `{"kind":"invitation","idempotencyKey":"acc-inv-`+slug(t.Name())+`"}`, true)
	if status != http.StatusOK {
		t.Fatalf("invite %d %s", status, raw)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark", `{"kind":"reminder","idempotencyKey":"acc-rem-`+slug(t.Name())+`"}`, true)
	if status != http.StatusOK {
		t.Fatalf("reminder %d %s", status, raw)
	}
	if status, _, raw = foreign.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark", `{"kind":"invitation","idempotencyKey":"nope"}`, true); status != http.StatusForbidden {
		t.Fatalf("foreign invite %d %s", status, raw)
	}

	product := insertPoolProduct(t, quoteID, band, amount, "physical", "Acceptance hamper "+slug(t.Name()))
	_ = insertPoolProduct(t, quoteID, band, amount, "physical", "Acceptance spare "+slug(t.Name()))
	recipient := signRecipient(t, env, email)
	status, gifts, raw := recipient.do(http.MethodGet, "/api/v1/recipient/campaigns/"+campaignID+"/gifts", "", false)
	if status != http.StatusOK {
		t.Fatalf("gifts %d %s", status, raw)
	}
	assertNoRecipientFinancialLeak(t, raw)
	if status, _, raw = recipient.do(http.MethodGet, base+"/finance/reports", "", false); status == http.StatusOK {
		t.Fatalf("recipient finance %s", raw)
	}
	_ = gifts

	body := confirmBody(product, "", "private-banyan-lane", "226010")
	status, order, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusCreated {
		t.Fatalf("confirm %d %s", status, raw)
	}
	reference := order["reference"].(string)
	orderID := order["id"].(string)
	status, again, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusOK || again["repeated"] != true || again["reference"] != reference {
		t.Fatalf("duplicate confirm %d %#v %s", status, again["repeated"], raw)
	}
	peers := []*apiClient{cloneClient(recipient), cloneClient(recipient)}
	codes := make([]int, len(peers))
	var wg sync.WaitGroup
	wg.Add(len(peers))
	for i, peer := range peers {
		go func(i int, peer *apiClient) {
			defer wg.Done()
			codes[i], _, _ = peer.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
		}(i, peer)
	}
	wg.Wait()
	for _, code := range codes {
		if code != http.StatusOK && code != http.StatusCreated {
			t.Fatalf("concurrent confirm %d", code)
		}
	}
	if scalar(t, `SELECT count(*) FROM gift_orders WHERE id=$1::uuid`, orderID) != 1 {
		t.Fatal("duplicate order row")
	}

	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/thank-you", `{}`, true); status != http.StatusOK {
		t.Fatalf("thanks %d %s", status, raw)
	}
	status, part, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK || part["thankYouCount"].(float64) < 1 || strings.Contains(raw, "private-banyan-lane") {
		t.Fatalf("hr visibility %s", raw)
	}
	_, _, hrCSV := owner.do(http.MethodGet, base+"/recipient-export.csv", "", false)
	if strings.Contains(hrCSV, "private-banyan-lane") {
		t.Fatal("private address in HR export")
	}
	status, detail, raw := owner.do(http.MethodGet, "/api/v1/admin/orders/"+orderID, "", false)
	if status != http.StatusOK || !strings.Contains(raw, "private-banyan-lane") {
		t.Fatalf("admin address %d %s", status, raw)
	}
	if status, _, raw = foreign.do(http.MethodGet, "/api/v1/admin/orders/"+orderID, "", false); status != http.StatusForbidden {
		t.Fatalf("foreign order %d %s", status, raw)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+orderID+"/status", `{"status":"packed","note":"acceptance pack"}`, true)
	if status != http.StatusOK {
		t.Fatalf("packed %d %s", status, raw)
	}
	_ = detail

	if _, err := testPool.Exec(t.Context(), `UPDATE campaigns SET selection_deadline = now() - interval '1 hour' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/close", `{}`, true)
	if status != http.StatusOK {
		t.Fatalf("close %d %s", status, raw)
	}
	number := "INV-ACC-" + strings.ToUpper(slug(t.Name()))
	status, invoice, raw := uploadInvoice(owner, campaignID, number, "2026-12-01", minimalPDF)
	if status != http.StatusCreated {
		t.Fatalf("invoice %d %s", status, raw)
	}
	invID := invoice["id"].(string)
	status, pdfBody := pdfGet(t, owner, base+"/invoices/"+invID+"/pdf")
	if status != http.StatusOK || !strings.Contains(pdfBody, "%PDF") {
		t.Fatalf("invoice download %d", status)
	}
	if status, _, _ = foreign.do(http.MethodGet, "/api/v1/companies/"+companyIDOf(t, foreign)+"/invoices/"+invID+"/pdf", "", false); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Fatalf("foreign invoice %d", status)
	}
	if status, _, _ = recipient.do(http.MethodGet, base+"/invoices/"+invID+"/pdf", "", false); status == http.StatusOK {
		t.Fatal("recipient downloaded invoice")
	}

	status, issue, raw := owner.do(http.MethodPost, base+"/support/issues", `{"category":"cannot_log_in","message":"Acceptance check for the invitations screen."}`, true)
	if status != http.StatusCreated {
		t.Fatalf("support %d %s", status, raw)
	}
	issueID := issue["issue"].(map[string]any)["id"].(string)
	if status, _, raw = foreign.do(http.MethodGet, "/api/v1/admin/support/issues/"+issueID, "", false); status != http.StatusForbidden {
		t.Fatalf("foreign support %d %s", status, raw)
	}
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
	photoEmail := "photo-" + slug(t.Name()) + "@example.com"
	status, photo, raw := postPublicSupportMultipart(t, env.server.URL, map[string]string{
		"category": "other", "name": "Photo", "email": photoEmail, "message": "Attached image for the acceptance drill.",
	}, png)
	if status != http.StatusCreated {
		t.Fatalf("photo %d %s", status, raw)
	}
	photoID := photo["issue"].(map[string]any)["id"].(string)
	var attachmentID string
	if err := testPool.QueryRow(t.Context(), `SELECT id::text FROM support_issue_attachments WHERE issue_id=$1::uuid`, photoID).Scan(&attachmentID); err != nil {
		t.Fatal(err)
	}
	if status, _, _ = foreign.do(http.MethodGet, "/api/v1/admin/support/issues/"+photoID+"/attachments/"+attachmentID, "", false); status != http.StatusForbidden {
		t.Fatalf("foreign attachment %d", status)
	}
	if status, _, _ = owner.do(http.MethodGet, "/api/v1/admin/support/issues/"+photoID+"/attachments/"+attachmentID, "", false); status != http.StatusOK {
		t.Fatalf("admin attachment %d", status)
	}

	status, dash, raw := owner.do(http.MethodGet, base+"/dashboard", "", false)
	if status != http.StatusOK {
		t.Fatalf("dashboard %d %s", status, raw)
	}
	if dash["needsAttention"] == nil {
		t.Fatalf("dashboard shape %#v", dash)
	}
	status, alerts, raw := owner.do(http.MethodGet, "/api/v1/admin/alerts", "", false)
	if status != http.StatusOK || len(alerts["alerts"].([]any)) < 1 {
		t.Fatalf("alerts %d %s", status, raw)
	}
	if status, _, _ = recipient.do(http.MethodGet, "/api/v1/admin/alerts", "", false); status == http.StatusOK {
		t.Fatal("recipient read admin alerts")
	}

	if status, _, _ = owner.do(http.MethodPost, "/api/v1/auth/logout", "", true); status != http.StatusNoContent {
		t.Fatalf("logout %d", status)
	}
	if status, _, _ = owner.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatalf("revoked session %d", status)
	}
}

func TestPhase18BoundedLoad(t *testing.T) {
	env, _ := startCompany(t)
	const requests = 24
	const workers = 8
	durations := make([]time.Duration, requests)
	codes := make([]int, requests)
	clients := make([]*apiClient, workers)
	for i := range clients {
		clients[i] = env.client(t)
	}
	var wg sync.WaitGroup
	jobs := make(chan int)
	wg.Add(workers)
	for id := range workers {
		go func(client *apiClient) {
			defer wg.Done()
			for i := range jobs {
				start := time.Now()
				codes[i], _, _ = client.do(http.MethodGet, "/readyz", "", false)
				durations[i] = time.Since(start)
			}
		}(clients[id])
	}
	for i := range requests {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	errors := 0
	for _, code := range codes {
		if code != http.StatusOK {
			errors++
		}
	}
	sorted := append([]time.Duration(nil), durations...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	p50 := sorted[len(sorted)/2]
	p95 := sorted[(len(sorted)*95)/100]
	t.Logf("local readyz n=%d workers=%d errors=%d p50=%s p95=%s max=%s", requests, workers, errors, p50, p95, sorted[len(sorted)-1])
	if errors != 0 {
		t.Fatalf("%d of %d requests failed", errors, requests)
	}
}
