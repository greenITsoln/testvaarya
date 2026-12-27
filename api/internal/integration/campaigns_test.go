//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCampaignDrafts(t *testing.T) {
	env, _ := startCompany(t)
	ensureBands(t)
	label := slug(t.Name()) + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	owner := registerCompany(t, env, "owner-"+label+"@example.com", "Campaign Co")
	other := registerCompany(t, env, "other-"+label+"@example.com", "Elsewhere Co")
	companyID := companyIDOf(t, owner)
	otherID := companyIDOf(t, other)
	base := "/api/v1/companies/" + companyID
	low, high := bandIDs(t)
	occasion := insertOccasion(t, "P10 Diwali "+label, "2000-01-01")
	office := addOffice(t, owner, base, "226001")
	foreign := addOffice(t, other, "/api/v1/companies/"+otherID, "226010")
	badOffice := insertOffice(t, companyID, "110001")

	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns", `{"occasionId":"`+occasion+`","audience":"nope"}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "employees, customers or others") {
		t.Fatalf("audience %d %s", status, raw)
	}
	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns", `{"occasionId":"`+occasion+`","audience":"others","audienceDescription":"   "}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "vendors, partners") {
		t.Fatalf("others %d %s", status, raw)
	}
	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns", `{"occasionId":"`+occasion+`","deliveryMode":"office","officeId":"`+foreign+`"}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "this company") {
		t.Fatalf("foreign office %d %s", status, raw)
	}
	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns", `{"occasionId":"`+occasion+`","deliveryMode":"office","officeId":"`+badOffice+`"}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "not currently serviceable") {
		t.Fatalf("pin %d %s", status, raw)
	}
	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns", `{"occasionId":"`+occasion+`","deadlinePolicy":"explicit","explicitDeadline":"2000-01-02"}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "past") {
		t.Fatalf("past deadline %d %s", status, raw)
	}

	created := createCampaign(t, owner, base, `{"occasionId":"`+occasion+`","deliveryMode":"individual"}`, "p10-create-"+label)
	if created["status"] != "draft" || created["audience"] != "employees" || created["stepCount"].(float64) != 6 || !strings.HasPrefix(created["publicRef"].(string), "VRY-") {
		t.Fatalf("created %#v", created)
	}
	if created["projection"].(map[string]any)["estimate"] != true || !strings.Contains(created["projection"].(map[string]any)["selectionUntilLabel"].(string), "Employees can choose until") {
		t.Fatalf("projection %#v", created["projection"])
	}
	if created["projection"].(map[string]any)["festiveWarning"] == "" {
		t.Fatalf("cutoff %#v", created["projection"])
	}
	replay := createCampaign(t, owner, base, `{"occasionId":"`+occasion+`","name":"Different"}`, "p10-create-"+label)
	if replay["id"] != created["id"] {
		t.Fatalf("idempotency %#v", replay["id"])
	}
	explicit := createCampaign(t, owner, base, `{"occasionId":"`+occasion+`","deliveryMode":"office","officeId":"`+office+`","deadlinePolicy":"explicit","explicitDeadline":"2099-06-01"}`, "p10-office-"+label)
	if explicit["deliveryMode"] != "office" || explicit["projection"].(map[string]any)["estimate"] != false || explicit["projection"].(map[string]any)["selectionUntil"] != "2099-06-01" {
		t.Fatalf("office draft %#v", explicit)
	}
	if explicit["projection"].(map[string]any)["arrivalFrom"] != "2099-06-06" || explicit["projection"].(map[string]any)["arrivalTo"] != "2099-06-09" {
		t.Fatalf("arrival %#v", explicit["projection"])
	}

	refs := map[string]struct{}{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			item := createCampaign(t, cloneClient(owner), base, `{"occasionId":"`+occasion+`","name":"Parallel `+fmt.Sprint(i)+`"}`, fmt.Sprintf("p10-parallel-%s-%d", label, i))
			mu.Lock()
			refs[item["publicRef"].(string)] = struct{}{}
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	if len(refs) != 6 {
		t.Fatalf("concurrent refs %d", len(refs))
	}

	id := created["id"].(string)
	if status, page, _ := owner.do(http.MethodGet, base+"/campaigns?q="+created["publicRef"].(string)+"&period=all&status=draft&occasionId="+occasion, "", false); status != http.StatusOK || page["total"].(float64) < 1 {
		t.Fatalf("list %#v", page)
	}
	if status, _, raw := other.do(http.MethodGet, base+"/campaigns/"+id, "", false); status != http.StatusNotFound || strings.Contains(raw, created["name"].(string)) == false && strings.Contains(raw, "Campaign Co") {
		if status != http.StatusNotFound {
			t.Fatalf("cross read %d %s", status, raw)
		}
	}
	if status, _, _ := other.do(http.MethodPatch, base+"/campaigns/"+id, `{"version":1,"occasionId":"`+occasion+`"}`, true); status != http.StatusNotFound {
		t.Fatalf("cross write %d", status)
	}

	fresh(t, env, owner)
	if status, _, _ := owner.do(http.MethodPost, base+"/team", `{"email":"view-`+label+`@example.com","role":"viewer"}`, true); status != http.StatusCreated {
		t.Fatalf("viewer invite %d", status)
	}
	viewer := loginMember(t, env, "view-"+label+"@example.com")
	if status, _, _ := viewer.do(http.MethodGet, base+"/campaigns/"+id, "", false); status != http.StatusOK {
		t.Fatalf("viewer read %d", status)
	}
	if status, _, _ := viewer.do(http.MethodPatch, base+"/campaigns/"+id, `{"version":1,"occasionId":"`+occasion+`","name":"Nope"}`, true); status != http.StatusForbidden {
		t.Fatalf("viewer write %d", status)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ := owner.do(http.MethodPost, base+"/team", `{"email":"hr-`+label+`@example.com","role":"hr_manager"}`, true); status != http.StatusCreated {
		t.Fatalf("hr invite %d", status)
	}
	hr := loginMember(t, env, "hr-"+label+"@example.com")
	hrCampaign := createCampaign(t, hr, base, `{"occasionId":"`+occasion+`","name":"HR draft"}`, "p10-hr-"+label)
	if hrCampaign["status"] != "draft" {
		t.Fatalf("hr %#v", hrCampaign)
	}

	ids := addRecipients(t, owner, base, low, high)
	version := int(created["version"].(float64))
	status, saved, raw := owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":`+jsonIDs(ids[:9])+`}`, true)
	if status != http.StatusOK || saved["participantCount"].(float64) != 9 {
		t.Fatalf("nine %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if status, ready, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/readiness", "", false); status != http.StatusOK || ready["ready"] != false || !strings.Contains(raw, "at least 10") || ready["status"] != "draft" {
		t.Fatalf("not ready %#v", ready)
	}
	status, saved, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":`+jsonIDs(ids[:10])+`}`, true)
	if status != http.StatusOK || saved["participantCount"].(float64) != 10 {
		t.Fatalf("ten %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":["`+ids[10]+`"]}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "active recipients") {
		t.Fatalf("inactive %d %s", status, raw)
	}
	status, summary, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/budget-summary", "", false)
	if status != http.StatusOK || summary["giftSubtotalPaise"].(float64) != 1_700_000 {
		t.Fatalf("subtotal 17000 %#v %s", summary, raw)
	}
	status, saved, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/budget", `{"version":`+fmt.Sprint(version)+`,"mode":"uniform","defaultBandId":"`+high+`","excludeImportedDefaults":false,"giftSubtotalPaise":1}`, true)
	if status != http.StatusOK {
		t.Fatalf("forged total %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if saved["giftSubtotalPaise"].(float64) != 1_700_000 {
		t.Fatalf("forged total applied %#v", saved["giftSubtotalPaise"])
	}
	status, saved, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/budget", `{"version":`+fmt.Sprint(version)+`,"mode":"group","groups":[{"budgetGroup":"Crew","bandId":"`+low+`"}],"overrides":[{"recipientId":"`+ids[0]+`","bandId":"`+high+`"}]}`, true)
	if status != http.StatusOK || saved["giftSubtotalPaise"].(float64) != 1_800_000 {
		t.Fatalf("override subtotal %#v %s", saved["giftSubtotalPaise"], raw)
	}
	version = int(saved["version"].(float64))
	var disabled string
	if err := testPool.QueryRow(context.Background(), `INSERT INTO budget_bands (label, amount_paise, active) VALUES ('P10 closed', 150001, false) RETURNING id::text`).Scan(&disabled); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/budget", `{"version":`+fmt.Sprint(version)+`,"mode":"uniform","defaultBandId":"`+disabled+`"}`, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("disabled band %d %s", status, raw)
	}
	status, saved, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/budget", `{"version":`+fmt.Sprint(version)+`,"mode":"group","groups":[{"budgetGroup":"Crew","bandId":"`+low+`"}],"clearOverrides":["`+ids[0]+`"]}`, true)
	if status != http.StatusOK || saved["giftSubtotalPaise"].(float64) != 1_700_000 {
		t.Fatalf("cleared override %#v %s", saved["giftSubtotalPaise"], raw)
	}
	version = int(saved["version"].(float64))

	one := insertProduct(t, "p10-one-"+label, low, true, true)
	_ = one
	if status, gifts, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/gifts", "", false); status != http.StatusOK || gifts["message"] == "" {
		t.Fatalf("one gift %#v %s", gifts, raw)
	}
	two := insertProduct(t, "p10-two-"+label, low, true, true)
	highA := insertProduct(t, "p10-high-a-"+label, high, true, true)
	highB := insertProduct(t, "p10-high-b-"+label, high, true, true)
	variant := insertProduct(t, "p10-var-"+label, low, true, true)
	if _, err := testPool.Exec(context.Background(), `INSERT INTO product_variants (product_id, option_name, option_value) VALUES ($1::uuid, 'Colour', 'Red'), ($1::uuid, 'Colour', 'Blue')`, variant); err != nil {
		t.Fatal(err)
	}
	if status, gifts, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/gifts", "", false); status != http.StatusOK || gifts["message"] != nil && gifts["message"] != "" {
		t.Fatalf("two gifts %#v %s", gifts, raw)
	}
	shortList := []string{highA, two}
	shortList = append(shortList, productIDsExcept(t, high, highB)...)
	if status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/pool", `{"version":`+fmt.Sprint(version)+`,"excludedProductIds":`+jsonIDs(shortList)+`}`, true); status != http.StatusOK {
		t.Fatalf("exclude one %d %s", status, raw)
	}
	version = version + 1
	if status, ready, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/readiness", "", false); status != http.StatusOK || ready["ready"] != false {
		t.Fatalf("still short %#v %s", ready, raw)
	}
	dead := insertProduct(t, "p10-out-"+label, low, false, true)
	if status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/pool", `{"version":`+fmt.Sprint(version)+`,"excludedProductIds":["`+dead+`"]}`, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("out of stock exclusion %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE products SET in_stock = false WHERE id = $1::uuid`, two); err != nil {
		t.Fatal(err)
	}
	if status, gifts, _ := owner.do(http.MethodGet, base+"/campaigns/"+id+"/gifts", "", false); status != http.StatusOK || gifts["message"] == "" {
		t.Fatalf("stock loss %#v", gifts["message"])
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE products SET in_stock = true WHERE id = $1::uuid`, two); err != nil {
		t.Fatal(err)
	}
	_ = highB

	stale := version
	if status, saved, raw = owner.do(http.MethodPatch, base+"/campaigns/"+id, `{"version":`+fmt.Sprint(version)+`,"occasionId":"`+occasion+`","name":"Saved name","currentStep":"details"}`, true); status != http.StatusOK {
		t.Fatalf("save %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPatch, base+"/campaigns/"+id, `{"version":`+fmt.Sprint(stale)+`,"occasionId":"`+occasion+`","name":"Stale"}`, true); status != http.StatusConflict || !strings.Contains(raw, "another session") {
		t.Fatalf("stale %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if status, _, _ = owner.do(http.MethodPost, "/api/v1/auth/logout", "", true); status != http.StatusNoContent && status != http.StatusOK {
		t.Fatalf("logout %d", status)
	}
	returned := loginMember(t, env, "owner-"+label+"@example.com")
	status, again, raw := returned.do(http.MethodGet, base+"/campaigns/"+id, "", false)
	if status != http.StatusOK || again["name"] != "Saved name" {
		t.Fatalf("resume %d %#v %s", status, again["name"], raw)
	}
	version = int(again["version"].(float64))
	if status, saved, raw = returned.do(http.MethodPut, base+"/campaigns/"+id+"/pool", `{"version":`+fmt.Sprint(version)+`,"excludedProductIds":[]}`, true); status != http.StatusOK {
		t.Fatalf("restore gifts %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	if status, ready, raw := returned.do(http.MethodGet, base+"/campaigns/"+id+"/readiness", "", false); status != http.StatusOK || ready["ready"] != true || ready["message"] != "Ready for billing and review" || ready["status"] != "draft" {
		t.Fatalf("ready %#v %s", ready, raw)
	}

	before := participantCount(t, id)
	status, dup, rawDup := doKey(t, returned, http.MethodPost, base+"/campaigns/"+id+"/duplicate", `{"version":`+fmt.Sprint(version)+`,"copyRecipients":false}`, "p10-dup-plain-"+label)
	if status != http.StatusCreated || dup["campaign"] == nil {
		t.Fatalf("duplicate %d %s", status, rawDup)
	}
	copy := dup["campaign"].(map[string]any)
	if copy["id"] == id || copy["publicRef"] == created["publicRef"] || copy["participantCount"].(float64) != 0 || participantCount(t, id) != before {
		t.Fatalf("plain duplicate %#v", copy)
	}
	var approvals int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM logo_placement_approvals WHERE campaign_id = $1::uuid`, copy["id"]).Scan(&approvals); err != nil || approvals != 0 {
		t.Fatalf("copied approval %d %v", approvals, err)
	}
	status, dupWith, rawWith := doKey(t, returned, http.MethodPost, base+"/campaigns/"+id+"/duplicate", `{"version":`+fmt.Sprint(version)+`,"copyRecipients":true}`, "p10-dup-people-"+label)
	if status != http.StatusCreated || dupWith["campaign"] == nil {
		t.Fatalf("duplicate people %d %s", status, rawWith)
	}
	withPeople := dupWith["campaign"].(map[string]any)
	if withPeople["participantCount"].(float64) != float64(before) || withPeople["id"] == id {
		t.Fatalf("copied people %#v", withPeople)
	}

	png := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	status, branded := uploadCampaignLogo(t, returned, companyID, id, version, png, true, true, "Thank you")
	if status != http.StatusOK || branded["placementApproved"] != true {
		t.Fatalf("logo %d %#v", status, branded["placementApproved"])
	}
	version = int(branded["version"].(float64))
	status, branded, raw = returned.do(http.MethodPut, base+"/campaigns/"+id+"/branding", `{"version":`+fmt.Sprint(version)+`,"greeting":"Thank you","useCompanyLogo":true,"saveGreetingAsDefault":true}`, true)
	if status != http.StatusOK || branded["skipBranding"] != true || branded["stepCount"].(float64) != 5 {
		t.Fatalf("skip %d %#v %s", status, branded["stepCount"], raw)
	}
	version = int(branded["version"].(float64))
	second := createCampaign(t, returned, base, `{"occasionId":"`+occasion+`"}`, "p10-return-"+label)
	if second["skipBranding"] != true || second["stepCount"].(float64) != 5 {
		t.Fatalf("returning %#v", second["stepCount"])
	}
	status, edited, raw := returned.do(http.MethodPost, base+"/campaigns/"+second["id"].(string)+"/branding/edit", `{"version":`+fmt.Sprint(int(second["version"].(float64)))+`}`, true)
	if status != http.StatusOK || edited["skipBranding"] != false || edited["stepCount"].(float64) != 6 {
		t.Fatalf("edit branding %d %#v %s", status, edited["stepCount"], raw)
	}
	status, replaced := uploadCampaignLogo(t, returned, companyID, id, version, append(png, 0x01), true, false, "Thank you")
	if status != http.StatusOK || replaced["placementApproved"] == true {
		t.Fatalf("replacement %#v", replaced["placementApproved"])
	}

	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET status = 'live' WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = returned.do(http.MethodPatch, base+"/campaigns/"+id, `{"version":1,"occasionId":"`+occasion+`","name":"Live edit"}`, true); status != http.StatusConflict || !strings.Contains(raw, "no longer be edited") {
		t.Fatalf("locked %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET status = 'draft' WHERE id = $1::uuid`, id); err != nil {
		t.Fatal(err)
	}

	failID := ids[1]
	if _, err := testPool.Exec(context.Background(), `
		CREATE OR REPLACE FUNCTION p10_fail_participant() RETURNS trigger AS $$
		BEGIN
		  IF NEW.recipient_id = '`+failID+`'::uuid THEN
		    RAISE EXCEPTION 'forced rollback';
		  END IF;
		  RETURN NEW;
		END $$ LANGUAGE plpgsql;
		DROP TRIGGER IF EXISTS p10_fail_participant ON campaign_participants;
		CREATE TRIGGER p10_fail_participant BEFORE INSERT ON campaign_participants
		FOR EACH ROW EXECUTE FUNCTION p10_fail_participant();
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DROP TRIGGER IF EXISTS p10_fail_participant ON campaign_participants; DROP FUNCTION IF EXISTS p10_fail_participant();`)
	})
	freshDraft := createCampaign(t, returned, base, `{"occasionId":"`+occasion+`","name":"Rollback"}`, "p10-rollback-"+label)
	freshVersion := int(freshDraft["version"].(float64))
	if status, _, _ = returned.do(http.MethodPut, base+"/campaigns/"+freshDraft["id"].(string)+"/participants", `{"version":`+fmt.Sprint(freshVersion)+`,"recipientIds":["`+ids[2]+`","`+failID+`"]}`, true); status != http.StatusInternalServerError {
		t.Fatalf("rollback status %d", status)
	}
	if participantCount(t, freshDraft["id"].(string)) != 0 {
		t.Fatal("rollback left participants")
	}
	if status, after, _ := returned.do(http.MethodGet, base+"/campaigns/"+freshDraft["id"].(string), "", false); status != http.StatusOK || int(after["version"].(float64)) != freshVersion {
		t.Fatalf("version rolled back %#v", after["version"])
	}
}

func cloneClient(client *apiClient) *apiClient {
	cookies := map[string]string{}
	for name, value := range client.cookies {
		cookies[name] = value
	}
	return &apiClient{t: client.t, base: client.base, cookies: cookies, csrf: client.csrf}
}

func createCampaign(t *testing.T, client *apiClient, base, body, key string) map[string]any {
	t.Helper()
	status, payload, raw := doKey(t, client, http.MethodPost, base+"/campaigns", body, key)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	return payload
}

func doKey(t *testing.T, client *apiClient, method, path, body, key string) (int, map[string]any, string) {
	t.Helper()
	req, err := http.NewRequest(method, client.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", client.csrf)
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	for name, value := range client.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	for _, cookie := range res.Cookies() {
		if cookie.MaxAge < 0 {
			delete(client.cookies, cookie.Name)
			continue
		}
		client.cookies[cookie.Name] = cookie.Value
	}
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return res.StatusCode, payload, string(raw)
}

func bandIDs(t *testing.T) (string, string) {
	t.Helper()
	var low, high string
	if err := testPool.QueryRow(context.Background(), `SELECT id::text FROM budget_bands WHERE amount_paise = 150000 AND active ORDER BY created_at LIMIT 1`).Scan(&low); err != nil {
		t.Fatal(err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT id::text FROM budget_bands WHERE amount_paise = 250000 AND active ORDER BY created_at LIMIT 1`).Scan(&high); err != nil {
		t.Fatal(err)
	}
	return low, high
}

func insertOccasion(t *testing.T, name, cutoff string) string {
	t.Helper()
	var id string
	err := testPool.QueryRow(context.Background(), `
		INSERT INTO occasions (name, active, cutoff_on, default_campaign_name, greeting)
		VALUES ($1, true, $2::date, $1, 'A warm hello')
		RETURNING id::text
	`, name, cutoff).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addOffice(t *testing.T, client *apiClient, base, pin string) string {
	t.Helper()
	status, body, raw := client.do(http.MethodPost, base+"/offices", officeJSON("Desk", pin), true)
	if status != http.StatusCreated {
		t.Fatalf("office %d %s", status, raw)
	}
	return body["id"].(string)
}

func insertOffice(t *testing.T, companyID, pin string) string {
	t.Helper()
	var id string
	err := testPool.QueryRow(context.Background(), `
		INSERT INTO company_offices (company_id, label, line1, city, state, pin)
		VALUES ($1::uuid, 'Far office', '1 Road', 'Delhi', 'Delhi', $2)
		RETURNING id::text
	`, companyID, pin).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addRecipients(t *testing.T, client *apiClient, base, low, high string) []string {
	t.Helper()
	var ids []string
	for i := 0; i < 10; i++ {
		band := low
		if i >= 8 {
			band = high
		}
		body := fmt.Sprintf(`{"name":"Person %02d","email":"person%02d-%s@example.com","phone":"900000%04d","budgetGroup":"Crew","bandId":"%s"}`, i, i, slug(t.Name()), 1000+i, band)
		status, created, raw := client.do(http.MethodPost, base+"/recipients", body, true)
		if status != http.StatusCreated {
			t.Fatalf("recipient %d %s", status, raw)
		}
		ids = append(ids, created["id"].(string))
	}
	status, inactive, raw := client.do(http.MethodPost, base+"/recipients", fmt.Sprintf(`{"name":"Inactive","email":"inactive-%s@example.com","phone":"9000000099","budgetGroup":"Crew","bandId":"%s"}`, slug(t.Name()), low), true)
	if status != http.StatusCreated {
		t.Fatalf("inactive create %d %s", status, raw)
	}
	if status, _, raw = client.do(http.MethodPost, base+"/recipients/"+inactive["id"].(string)+"/deactivate", `{}`, true); status != http.StatusOK {
		t.Fatalf("deactivate %d %s", status, raw)
	}
	ids = append(ids, inactive["id"].(string))
	return ids
}

func jsonIDs(ids []string) string {
	return `["` + strings.Join(ids, `","`) + `"]`
}

func participantCount(t *testing.T, campaignID string) int {
	t.Helper()
	var count int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM campaign_participants WHERE campaign_id = $1::uuid`, campaignID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func productIDsExcept(t *testing.T, band string, keep string) []string {
	t.Helper()
	rows, err := testPool.Query(context.Background(), `SELECT id::text FROM products WHERE band_id = $1::uuid AND id <> $2::uuid AND active AND in_stock`, band, keep)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

func insertProduct(t *testing.T, sku, band string, stock, active bool) string {
	t.Helper()
	var id string
	err := testPool.QueryRow(context.Background(), `
		INSERT INTO products (sku, slug, name, description, band_id, campaign_price_paise, in_stock, active, bundle_contents)
		VALUES ($1, $1, $1, 'Sample bundle', $2::uuid, 150000, $3, $4, ARRAY['Sample bundle','Note'])
		RETURNING id::text
	`, sku, band, stock, active).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func uploadCampaignLogo(t *testing.T, client *apiClient, companyID, campaignID string, version int, body []byte, saveCompany, approve bool, greeting string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="logo.png"`},
		"Content-Type":        {"image/png"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatal(err)
	}
	_ = writer.WriteField("version", fmt.Sprint(version))
	_ = writer.WriteField("greeting", greeting)
	if saveCompany {
		_ = writer.WriteField("saveAsCompany", "true")
	}
	if approve {
		_ = writer.WriteField("approvePlacement", "true")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, client.base+"/api/v1/companies/"+companyID+"/campaigns/"+campaignID+"/branding/logo", &buf)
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
	raw, _ := io.ReadAll(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("logo upload %d %s", res.StatusCode, raw)
	}
	return res.StatusCode, payload
}
