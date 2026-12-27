//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"varyaa/api"
	"varyaa/api/internal/area"
	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
	"varyaa/api/internal/catalogue"
	"varyaa/api/internal/company"
	"varyaa/api/internal/files"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/mail"
	"varyaa/api/internal/participation"
	"varyaa/api/internal/payment"
	"varyaa/api/internal/reporting"
	"varyaa/api/internal/recipient"
	"varyaa/api/internal/selection"
	"varyaa/api/internal/support"
)

func TestCompanyAccess(t *testing.T) {
	env, blobs := startCompany(t)
	owner := registerCompany(t, env, "owner-"+t.Name()+"@example.com", "North Co")
	other := registerCompany(t, env, "other-"+t.Name()+"@example.com", "South Co")
	companyID := companyIDOf(t, owner)
	otherID := companyIDOf(t, other)

	status, profile, _ := owner.do(http.MethodPatch, "/api/v1/companies/"+companyID, `{"legalName":"North Co","website":"https://north.example","companySize":"10-249"}`, true)
	if status != http.StatusOK || profile["displayName"] != "North Co" {
		t.Fatalf("display fallback %d %#v", status, profile)
	}
	status, profile, _ = owner.do(http.MethodPatch, "/api/v1/companies/"+companyID, `{"legalName":"Northwind Renamed","displayName":"Northwind","website":"https://north.example","companySize":"10-249"}`, true)
	if status != http.StatusOK || profile["legalName"] != "Northwind Renamed" {
		t.Fatalf("rename %d %#v", status, profile)
	}
	status, profile, _ = owner.do(http.MethodGet, "/api/v1/companies/"+companyID, "", false)
	if status != http.StatusOK || profile["legalName"] != "Northwind Renamed" || profile["hr"].(map[string]any)["email"] == "" {
		t.Fatalf("profile refresh %#v", profile)
	}
	if status, _, _ = owner.do(http.MethodPatch, "/api/v1/companies/"+companyID, `{"legalName":"","displayName":"x"}`, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid profile %d", status)
	}
	if status, _, _ = owner.do(http.MethodGet, "/api/v1/companies/"+otherID, "", false); status != http.StatusNotFound {
		t.Fatalf("cross read %d", status)
	}
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+otherID+"/offices", officeJSON("HQ", "226010"), true); status != http.StatusNotFound {
		t.Fatalf("cross write %d", status)
	}

	fresh(t, env, owner)
	status, added, _ := owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team", `{"email":"hr-`+t.Name()+`@example.com","role":"hr_manager"}`, true)
	if status != http.StatusCreated || added["onboardingPath"] != "/login/company?live=1" {
		t.Fatalf("add teammate %d %#v", status, added)
	}
	member := added["member"].(map[string]any)
	if member["status"] != "pending" {
		t.Fatalf("pending %#v", member)
	}
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team", `{"email":"hr-`+t.Name()+`@example.com","role":"viewer"}`, true); status != http.StatusConflict {
		t.Fatalf("duplicate %d", status)
	}
	hr := loginMember(t, env, "hr-"+t.Name()+"@example.com")
	if status, _, _ = hr.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team", `{"email":"nope@example.com","role":"viewer"}`, true); status != http.StatusForbidden {
		t.Fatalf("hr team write %d", status)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPatch, "/api/v1/companies/"+companyID+"/team/"+member["id"].(string), `{"role":"viewer"}`, true); status != http.StatusNoContent {
		t.Fatalf("demote %d", status)
	}
	viewer := hr
	if status, _, _ = viewer.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", officeJSON("Blocked", "226010"), true); status != http.StatusForbidden {
		t.Fatalf("viewer write %d", status)
	}
	if status, bill, _ := viewer.do(http.MethodGet, "/api/v1/companies/"+companyID+"/billing", "", false); status != http.StatusOK || bill["gstin"] != nil && bill["gstin"] != "" {
		t.Fatalf("viewer billing %d %#v", status, bill)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPatch, "/api/v1/companies/"+companyID+"/team/"+member["id"].(string), `{"role":"hr_manager"}`, true); status != http.StatusNoContent {
		t.Fatalf("promote %d", status)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team/"+member["id"].(string)+"/make-owner", "", true); status != http.StatusNoContent {
		t.Fatalf("make owner %d", status)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team/"+member["id"].(string)+"/deactivate", "", true); status != http.StatusNoContent {
		t.Fatalf("deactivate second owner %d", status)
	}
	if status, _, _ = viewer.do(http.MethodGet, "/api/v1/companies/"+companyID, "", false); status != http.StatusNotFound {
		t.Fatalf("revoked access %d", status)
	}
	status, team, _ := owner.do(http.MethodGet, "/api/v1/companies/"+companyID+"/team", "", false)
	members := team["members"].([]any)
	var ownerMembership string
	for _, item := range members {
		row := item.(map[string]any)
		if row["role"] == "owner" {
			ownerMembership = row["id"].(string)
		}
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team/"+ownerMembership+"/deactivate", "", true); status != http.StatusConflict {
		t.Fatalf("last owner %d", status)
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			codes[i], _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/team/"+ownerMembership+"/deactivate", "", true)
		}(i)
	}
	wg.Wait()
	for _, code := range codes {
		if code != http.StatusConflict {
			t.Fatalf("concurrent owner removal %d", code)
		}
	}

	for i, pin := range []string{"226010", "226001", "226010"} {
		label := []string{"HQ", "Plant", "Depot"}[i]
		if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", officeJSON(label, pin), true); status != http.StatusCreated {
			t.Fatalf("office %s %d", label, status)
		}
	}
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", officeJSON("Extra", "226010"), true); status != http.StatusConflict {
		t.Fatalf("fourth office %d", status)
	}
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", officeJSON("Far", "110001"), true); status != http.StatusUnprocessableEntity {
		t.Fatalf("bad pin %d", status)
	}

	env.clock.Advance(11 * time.Minute)
	if status, _, _ = owner.do(http.MethodPut, "/api/v1/companies/"+companyID+"/billing", `{"legalName":"North Billing","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","gstin":"09ABCDE1234F1Z5","phone":"9000000000","email":"pay@example.com"}`, true); status != http.StatusForbidden {
		t.Fatalf("billing without fresh otp %d", status)
	}
	env.clock.Advance(16 * time.Minute)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPut, "/api/v1/companies/"+companyID+"/billing", `{"legalName":"North Billing","gstin":"not-a-gstin"}`, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("bad gstin %d", status)
	}
	status, bill, _ := owner.do(http.MethodPut, "/api/v1/companies/"+companyID+"/billing", `{"legalName":"North Billing","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","gstin":"09ABCDE1234F1Z5","phone":"9000000000","email":"pay@example.com"}`, true)
	if status != http.StatusOK || bill["gstin"] != "09ABCDE1234F1Z5" {
		t.Fatalf("billing %d %#v", status, bill)
	}

	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
	status, uploaded, raw := uploadLogo(t, owner, companyID, "image/png", png)
	if status != http.StatusCreated {
		t.Fatalf("logo %d %s", status, raw)
	}
	fileID := uploaded["fileId"].(string)
	if status, _, _ = other.do(http.MethodGet, "/api/v1/companies/"+companyID+"/files/"+fileID, "", false); status != http.StatusNotFound {
		t.Fatalf("cross file %d", status)
	}
	if status, _, body := owner.do(http.MethodGet, "/api/v1/companies/"+companyID+"/files/"+fileID, "", false); status != http.StatusOK || len(body) < 8 {
		t.Fatalf("download %d", status)
	}
	jpeg := []byte{0xff, 0xd8, 0xff, 0x00}
	if status, _, _ = uploadLogo(t, owner, companyID, "image/png", jpeg); status != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch %d", status)
	}
	if status, _, _ = uploadLogo(t, owner, companyID, "text/plain", []byte("hello")); status != http.StatusUnprocessableEntity {
		t.Fatalf("type %d", status)
	}
	big := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{1}, 2_000_000)...)
	if status, _, _ = uploadLogo(t, owner, companyID, "image/png", big); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize %d", status)
	}
	if blobs.Count() > 4 {
		t.Fatalf("failed uploads left %d blobs", blobs.Count())
	}

	adminEmail := "admin-co-" + strings.ToLower(t.Name()) + "@example.com"
	svc := serviceFor(t, env)
	if _, _, err := svc.BootstrapAdmin(context.Background(), adminEmail, "local-admin-pass-1", "Varyaa Admin"); err != nil {
		t.Fatal(err)
	}
	var adminID string
	if err := testPool.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email_normalized=$1`, adminEmail).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	companySvc := company.New(testPool, svc, blobs, area.NewFixture([]string{"226010"}), 2_000_000)
	if err := companySvc.AdminHRContact(context.Background(), adminID, companyID, ownerUserID(t, owner), "9000000099", "Director", "req-hr"); err != nil {
		t.Fatal(err)
	}
	var audits int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE company_id=$1::uuid AND action='admin.hr_contact'`, companyID).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("hr audit %d %v", audits, err)
	}
	if err := companySvc.AdminRecover(context.Background(), adminID, companyID, ownerMembership, "Previous owner left without a handover", "req-recover"); err != nil {
		t.Fatal(err)
	}
}

func ownerUserID(t *testing.T, client *apiClient) string {
	t.Helper()
	status, body, _ := client.do(http.MethodGet, "/api/v1/auth/session", "", false)
	if status != http.StatusOK {
		t.Fatalf("owner session %d", status)
	}
	companies := body["companies"].([]any)
	id := companies[0].(map[string]any)["id"].(string)
	_, profile, _ := client.do(http.MethodGet, "/api/v1/companies/"+id, "", false)
	hr := profile["hr"].(map[string]any)
	return hr["userId"].(string)
}

func startCompany(t *testing.T) (authEnv, *files.Memory) {
	t.Helper()
	clock := newClock()
	box := mail.NewMemory()
	logs := &bytes.Buffer{}
	authSvc, err := auth.NewService(testPool, auth.Options{
		Pepper: strings.Repeat("p", 32), SessionSecret: strings.Repeat("s", 32),
		TOTPKey: bytes.Repeat([]byte{9}, 32), Sender: box, Clock: clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	blobs := files.NewMemory()
	svc := company.New(testPool, authSvc, blobs, area.NewFixture([]string{"226001", "226010"}), 2_000_000)
	people := recipient.New(testPool, area.NewFixture([]string{"226001", "226010"}), recipient.DefaultLimits())
	drafts := campaign.New(testPool, area.NewFixture([]string{"226001", "226010"}), blobs, clock.Now)
	sim := payment.NewSimulator(strings.Repeat("s", 32))
	pays := payment.New(testPool, sim, "test", "local", clock.Now)
	quotes := finance.New(testPool, drafts, authSvc, "http://127.0.0.1:5199", "test", []byte(strings.Repeat("s", 32)), clock.Now)
	quotes.SetFileStore(blobs)
	quotes.SetPaymentGate(pays)
	changes := participation.New(testPool, quotes, authSvc, clock.Now)
	authSvc.UseRecipientGate(changes)
	cat := catalogue.New(testPool, blobs)
	choices := selection.New(testPool, clock.Now, blobs)
	cat.SetStockHook(choices.FlagUnavailable)
	reports := reporting.New(testPool, quotes, clock.Now)
	help := support.New(testPool, blobs, clock.Now)
	server := api.NewServer(api.ServerDeps{
		WebOrigin: "http://127.0.0.1:5199", DB: testPool, Auth: authSvc, Company: svc, Recipients: people, Campaigns: drafts,
		Finance: quotes, Payments: pays, Participation: changes, Catalogue: cat, Selection: choices, Reporting: reports,
		Support: help,
	})
	ts := httptest.NewServer(server.Handler)
	t.Cleanup(ts.Close)
	return authEnv{server: ts, mail: box, clock: clock, logs: logs, pay: pays, sim: sim}, blobs
}

func companyIDOf(t *testing.T, client *apiClient) string {
	t.Helper()
	status, body, _ := client.do(http.MethodGet, "/api/v1/auth/session", "", false)
	if status != http.StatusOK {
		t.Fatalf("session %d", status)
	}
	companies := body["companies"].([]any)
	return companies[0].(map[string]any)["id"].(string)
}

func fresh(t *testing.T, env authEnv, client *apiClient) {
	t.Helper()
	if status, _, _ := client.do(http.MethodPost, "/api/v1/auth/sensitive/otp", "", true); status == http.StatusTooManyRequests {
		env.clock.Advance(16 * time.Minute)
		if status, _, _ = client.do(http.MethodPost, "/api/v1/auth/sensitive/otp", "", true); status != http.StatusOK {
			t.Fatalf("fresh otp %d", status)
		}
	} else if status != http.StatusOK {
		t.Fatalf("fresh otp %d", status)
	}
	if status, _, _ := client.do(http.MethodPost, "/api/v1/auth/sensitive/verify", `{"code":"`+env.code(t)+`"}`, true); status != http.StatusOK {
		t.Fatalf("fresh verify")
	}
}

func loginMember(t *testing.T, env authEnv, email string) *apiClient {
	t.Helper()
	client := env.client(t)
	env.clock.Advance(61 * time.Second)
	if status, _, _ := client.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+email+`"}`, false); status != http.StatusOK {
		t.Fatalf("member otp %d", status)
	}
	if status, _, _ := client.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false); status != http.StatusOK {
		t.Fatalf("member verify %d", status)
	}
	return client
}

func officeJSON(label, pin string) string {
	return `{"label":"` + label + `","line1":"1 Road","line2":"","city":"Lucknow","state":"Uttar Pradesh","pin":"` + pin + `","contactName":"Desk","contactPhone":"9000000000","default":false}`
}

func uploadLogo(t *testing.T, client *apiClient, companyID, contentType string, body []byte) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreatePart(map[string][]string{"Content-Disposition": {`form-data; name="file"; filename="logo.bin"`}, "Content-Type": {contentType}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	req, err := http.NewRequest(http.MethodPost, client.base+"/api/v1/companies/"+companyID+"/logo", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-CSRF-Token", client.csrf)
	for name, value := range client.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw := new(bytes.Buffer)
	_, _ = raw.ReadFrom(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw.Bytes(), &payload)
	return res.StatusCode, payload, raw.String()
}
