//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"varyaa/api"
	"varyaa/api/internal/auth"
	"varyaa/api/internal/catalogue"
	"varyaa/api/internal/company"
	"varyaa/api/internal/files"
	"varyaa/api/internal/mail"
)

func TestCatalogueEnquiriesAndPins(t *testing.T) {
	clock := newClock()
	box := mail.NewMemory()
	authSvc, err := auth.NewService(testPool, auth.Options{
		Pepper: strings.Repeat("p", 32), SessionSecret: strings.Repeat("s", 32),
		TOTPKey: bytes.Repeat([]byte{9}, 32), Sender: box, Clock: clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	blobs := files.NewMemory()
	cat := catalogue.New(testPool, blobs)
	comp := company.New(testPool, authSvc, blobs, catalogue.Policy{Pins: catalogue.Pins{Pool: testPool}}, 2_000_000)
	ts := httptest.NewServer(api.NewServer(api.ServerDeps{
		WebOrigin: "http://127.0.0.1:5199", DB: testPool, Auth: authSvc, Company: comp, Catalogue: cat,
	}).Handler)
	t.Cleanup(ts.Close)
	env := authEnv{server: ts, mail: box, clock: clock, logs: &bytes.Buffer{}}
	if err := catalogue.Seed(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Seed(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	if err := catalogue.Seed(context.Background(), testPool, "production"); err == nil {
		t.Fatal("production seed was accepted")
	}

	public := env.client(t)
	status, body, raw := public.do(http.MethodGet, "/api/v1/catalogue/products?band=INR%202500", "", false)
	if status != http.StatusOK || strings.Contains(raw, "procurement") || strings.Contains(raw, "campaignPrice") || strings.Contains(raw, "vendor") {
		t.Fatalf("public leak %d %s", status, raw)
	}
	products := body["products"].([]any)
	if len(products) < 3 {
		t.Fatalf("seeded band %d", len(products))
	}

	owner := registerCompany(t, env, "cat-owner-"+t.Name()+"@example.com", "Catalogue Co")
	companyID := companyIDOf(t, owner)
	status, _, _ = owner.do(http.MethodPost, "/api/v1/admin/catalogue/products", `{"sku":"NOPE","name":"Nope","campaignPricePaise":100,"fulfilment":"physical"}`, true)
	if status != http.StatusForbidden {
		t.Fatalf("company admin write %d", status)
	}
	if status, _, _ = public.do(http.MethodGet, "/api/v1/admin/enquiries", "", false); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("public enquiries %d", status)
	}

	adminEmail := "cat-admin-" + strings.ToLower(t.Name()) + "@example.com"
	if _, _, err := authSvc.BootstrapAdmin(context.Background(), adminEmail, "local-admin-pass-1", "Varyaa Admin"); err != nil {
		t.Fatal(err)
	}
	var adminID string
	if err := testPool.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email_normalized=$1`, adminEmail).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	bandID, err := cat.CreateBand(context.Background(), adminID, "t", "INR 1500 duplicate", 150000)
	if err == nil || bandID != "" {
		t.Fatal("duplicate band accepted")
	}
	_, err = cat.CreateBand(context.Background(), adminID, "t", "Bad", 0)
	if err == nil {
		t.Fatal("zero band accepted")
	}
	_, err = cat.CreateProduct(context.Background(), adminID, "t", catalogue.ProductInput{SKU: "VY-SEED-01", Name: "Again", CampaignPricePaise: 100, Fulfilment: "physical"})
	if err == nil {
		t.Fatal("duplicate sku accepted")
	}
	bands, err := cat.Bands(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, band := range bands {
		if band.Label == "INR 2500" && band.AvailableGiftCount < 2 {
			t.Fatalf("band count %#v", band)
		}
	}
	if err := cat.AddPin(context.Background(), adminID, "t", "22", "Short"); err == nil {
		t.Fatal("short pin accepted")
	}
	if err := cat.AddPin(context.Background(), adminID, "t", "226001", "Again"); err == nil {
		t.Fatal("duplicate pin accepted")
	}
	if err := cat.SetPinActive(context.Background(), adminID, "226010", "t", false); err != nil {
		t.Fatal(err)
	}
	status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", `{"label":"Closed","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","contactName":"Desk","contactPhone":"9000000000"}`, true)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("inactive pin %d", status)
	}
	if err := cat.SetPinActive(context.Background(), adminID, "226010", "t", true); err != nil {
		t.Fatal(err)
	}
	if err := cat.UpdateSettings(context.Background(), adminID, "t", map[string]any{"rateBps": 1800, "unusedAmountTreatment": "pending"}); err == nil {
		t.Fatal("invented tax rate accepted")
	}

	enquiry := env.client(t)
	payload := `{"name":"Rhea","workEmail":"rhea@example.com","phone":"9000000000","company":"Northwind","employeeRange":"10-249","interests":["festival"],"launchTiming":"exploring","city":"Lucknow","budgetNote":""}`
	status, created, _ := enquiry.do(http.MethodPost, "/api/v1/enquiries", payload, false)
	if status != http.StatusCreated {
		t.Fatalf("enquiry %d %#v", status, created)
	}
	status, again, _ := enquiry.do(http.MethodPost, "/api/v1/enquiries", payload, false)
	if status != http.StatusCreated || again["id"] != created["id"] {
		t.Fatalf("duplicate enquiry %#v %#v", created, again)
	}
	var alerts int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM dashboard_alerts WHERE event_type='enquiry.created' AND entity_id=$1`, created["id"]).Scan(&alerts); err != nil || alerts != 1 {
		t.Fatalf("alerts %d %v", alerts, err)
	}
	if err := cat.UpdateEnquiry(context.Background(), adminID, created["id"].(string), "in_progress", "Called the office", "t"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		body := strings.Replace(payload, "Northwind", "Other"+string(rune('A'+i)), 1)
		body = strings.Replace(body, "rhea@example.com", "rhea"+string(rune('a'+i))+"@example.com", 1)
		status, _, _ = enquiry.do(http.MethodPost, "/api/v1/enquiries", body, false)
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("enquiry rate %d", status)
	}
}

func TestCatalogueJSONHasNoProcurement(t *testing.T) {
	raw, _ := json.Marshal(catalogue.PublicProduct{Name: "Sample"})
	if strings.Contains(string(raw), "procurement") || strings.Contains(string(raw), "vendor") {
		t.Fatal(string(raw))
	}
}
