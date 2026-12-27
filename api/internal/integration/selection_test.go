//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"varyaa/api/internal/finance"
)

func TestEmployeeGiftConfirmation(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, _, _ := liveCampaign(t, "gift")
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	first := insertPoolProduct(t, quoteID, band, amount, "physical", "Clay hamper "+slug(t.Name()))
	second := insertPoolProduct(t, quoteID, band, amount, "physical", "Olive hamper "+slug(t.Name()))
	digital := insertPoolProduct(t, quoteID, band, amount, "digital", "Digital note "+slug(t.Name()))
	var variant string
	if err := testPool.QueryRow(context.Background(), `INSERT INTO product_variants (product_id, option_name, option_value) VALUES ($1::uuid, 'Colour', 'Clay') RETURNING id::text`, first).Scan(&variant); err != nil {
		t.Fatal(err)
	}
	recipient := signRecipient(t, env, email)
	status, page, raw := recipient.do(http.MethodGet, "/api/v1/recipient/campaigns/"+campaignID+"/gifts", "", false)
	if status != http.StatusOK {
		t.Fatalf("gifts %d %s", status, raw)
	}
	assertNoRecipientFinancialLeak(t, raw)
	gifts := page["gifts"].([]any)
	if page["campaign"].(map[string]any)["showCategoryChips"] != (len(gifts) >= 6) {
		t.Fatalf("chips %v for %d gifts", page["campaign"].(map[string]any)["showCategoryChips"], len(gifts))
	}
	if !strings.Contains(raw, "A gift from ") || !strings.Contains(raw, "Included in your gift collection") {
		t.Fatalf("greeting copy %s", raw)
	}
	status, checked, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/delivery", `{"pin":"110001"}`, true)
	if status != http.StatusOK || checked["ok"] == true || checked["message"] != "Sorry, we don't deliver to this PIN code yet. Please contact 9511461158." {
		t.Fatalf("pin %#v %s", checked, raw)
	}
	bad := confirmBody(first, "", "Near the private banyan", "226010")
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", bad, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("missing variant %d %s", status, raw)
	}
	body := confirmBody(first, variant, "Near the private banyan", "226010")
	status, order, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusCreated || order["status"] != "selected" || !strings.HasPrefix(order["reference"].(string), "ORD-") {
		t.Fatalf("confirm %d %#v %s", status, order["reference"], raw)
	}
	if strings.Contains(raw, "You'll get an OTP") {
		t.Fatal("delivery OTP wording")
	}
	status, again, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true)
	if status != http.StatusOK || again["repeated"] != true || again["reference"] != order["reference"] {
		t.Fatalf("replay %d %#v %s", status, again["repeated"], raw)
	}
	other := confirmBody(second, "", "Near the private banyan", "226010")
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", other, true); status != http.StatusConflict {
		t.Fatalf("conflicting product %d %s", status, raw)
	}
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/thank-you", `{}`, true); status != http.StatusOK {
		t.Fatalf("thanks %d %s", status, raw)
	}
	if status, thanks, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/thank-you", `{}`, true); status != http.StatusOK || thanks["repeated"] != true {
		t.Fatalf("thanks replay %d %#v %s", status, thanks["repeated"], raw)
	}
	var colleagueEmail string
	if err := testPool.QueryRow(context.Background(), `SELECT r.email_normalized FROM funded_participations fp JOIN recipients r ON r.id = fp.recipient_id WHERE fp.campaign_id=$1::uuid AND r.email_normalized <> $2 AND fp.state='funded' LIMIT 1`, campaignID, email).Scan(&colleagueEmail); err != nil {
		t.Fatal(err)
	}
	colleague := signRecipient(t, env, colleagueEmail)
	if status, _, raw = colleague.do(http.MethodGet, "/api/v1/recipient/orders/"+order["id"].(string), "", false); status != http.StatusNotFound {
		t.Fatalf("foreign order %d %s", status, raw)
	}
	if status, digitalOrder, raw := colleague.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", `{"productId":"`+digital+`","delivery":{}}`, true); status != http.StatusCreated || digitalOrder["deliveryMode"] != "digital" || digitalOrder["address"] != nil {
		t.Fatalf("digital %d %#v %s", status, digitalOrder["deliveryMode"], raw)
	}
	companyID := companyIDOf(t, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK || view["thankYouCount"].(float64) != 1 || !strings.Contains(raw, "Thank you for this thoughtful gift") || strings.Contains(raw, "private banyan") {
		t.Fatalf("hr thanks %#v %s", view["thankYouCount"], raw)
	}
	status, _, raw = owner.do(http.MethodGet, "/api/v1/companies/"+companyID+"/recipient-export.csv", "", false)
	if status != http.StatusOK || strings.Contains(raw, "private banyan") {
		t.Fatalf("export leaked address %d %s", status, raw)
	}
	fresh(t, env, owner)
	promoteAdmin(t, companyID)
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/catalogue/products/"+first+"/availability", `{"inStock":false,"active":true}`, true); status != http.StatusNoContent {
		t.Fatalf("stock %d %s", status, raw)
	}
	status, card, raw := recipient.do(http.MethodGet, "/api/v1/recipient/campaigns/"+campaignID, "", false)
	if status != http.StatusOK || card["reselectionRequired"] != true || card["previousGift"] == "" {
		t.Fatalf("reselection %#v %s", card["status"], raw)
	}
	if scalar(t, `SELECT count(*) FROM stock_exceptions WHERE order_id=$1::uuid AND status='open'`, order["id"]) != 1 {
		t.Fatal("stock exception was not recorded once")
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/catalogue/products/"+first+"/availability", `{"inStock":false,"active":true}`, true); status != http.StatusNoContent {
		t.Fatal(raw)
	}
	if scalar(t, `SELECT count(*) FROM stock_exceptions WHERE order_id=$1::uuid`, order["id"]) != 1 {
		t.Fatal("repeated stock update duplicated the exception")
	}
	replacement := confirmBody(second, "", "Near the private banyan", "226010")
	status, replaced, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/replace", replacement, true)
	if status != http.StatusCreated || replaced["productName"] == card["previousGift"] || replaced["reference"] != order["reference"] {
		t.Fatalf("replace %d %#v %s", status, replaced["productName"], raw)
	}
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/replace", replacement, true); status != http.StatusConflict {
		t.Fatalf("second replace %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM gift_orders WHERE funded_participation_id=(SELECT funded_participation_id FROM gift_orders WHERE id=$1::uuid)`, order["id"]) != 1 {
		t.Fatal("replacement created another order")
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+order["id"].(string)+"/status", `{"status":"order_confirmed","note":"packed by hand"}`, true); status != http.StatusOK {
		t.Fatalf("commit status %d %s", status, raw)
	}
	var committed string
	if err := testPool.QueryRow(context.Background(), `SELECT committed_at::text FROM gift_orders WHERE id=$1::uuid`, order["id"]).Scan(&committed); err != nil || committed == "" {
		t.Fatalf("committed_at %s %v", committed, err)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/orders/"+order["id"].(string)+"/status", `{"status":"selected","note":"move back"}`, true); status != http.StatusOK {
		t.Fatal(raw)
	}
	var still string
	if err := testPool.QueryRow(context.Background(), `SELECT committed_at::text FROM gift_orders WHERE id=$1::uuid`, order["id"]).Scan(&still); err != nil || still != committed {
		t.Fatalf("commitment erased %s %s", still, committed)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/catalogue/products/"+second+"/availability", `{"inStock":false,"active":true}`, true); status != http.StatusNoContent {
		t.Fatal(raw)
	}
	status, card, raw = recipient.do(http.MethodGet, "/api/v1/recipient/campaigns/"+campaignID, "", false)
	if status != http.StatusOK || card["reselectionRequired"] == true {
		t.Fatalf("post-commitment reopened %#v %s", card["reselectionRequired"], raw)
	}
	if scalar(t, `SELECT count(*) FROM stock_exceptions WHERE order_id=$1::uuid AND phase='post_commitment'`, order["id"]) != 1 {
		t.Fatal("post-commitment exception missing")
	}
}

func TestSelectionPrivacyAndEligibility(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, low, _ := liveCampaign(t, "elig")
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	product := insertPoolProduct(t, quoteID, band, amount, "physical", "Eligible "+slug(t.Name()))
	recipient := signRecipient(t, env, email)
	if status, _, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/thank-you", `{}`, true); status != http.StatusConflict {
		t.Fatalf("thanks before confirm %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET selection_deadline = '2030-01-01T00:00:00Z' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	body := confirmBody(product, "", "Lane", "226010")
	if status, _, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", body, true); status != http.StatusConflict {
		t.Fatalf("expired confirm %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET selection_deadline = '2099-01-08T00:00:00Z' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	fresh(t, env, owner)
	companyID := companyIDOf(t, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK {
		t.Fatal(raw)
	}
	var fromID, fromEmail string
	if err := testPool.QueryRow(context.Background(), `SELECT fp.recipient_id::text, r.email_normalized FROM funded_participations fp JOIN recipients r ON r.id = fp.recipient_id WHERE fp.campaign_id=$1::uuid AND fp.state='funded' AND r.email_normalized <> $2 LIMIT 1`, campaignID, email).Scan(&fromID, &fromEmail); err != nil {
		t.Fatal(err)
	}
	replacementID := createPerson(t, owner, base, "swapin", low)
	var replacementEmail string
	if err := testPool.QueryRow(context.Background(), `SELECT email_normalized FROM recipients WHERE id=$1::uuid`, replacementID).Scan(&replacementEmail); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/swap", fmt.Sprintf(`{"version":%d,"fromRecipientId":"%s","toRecipientId":"%s","reason":"Left the team"}`, int(view["version"].(float64)), fromID, replacementID), true); status != http.StatusOK {
		t.Fatalf("swap %d %s", status, raw)
	}
	old := env.client(t)
	if status, _, raw = old.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+fromEmail+`"}`, false); status != http.StatusOK {
		t.Fatal(raw)
	}
	if status, payload, raw := old.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+fromEmail+`","code":"`+env.code(t)+`"}`, false); status != http.StatusOK || payload["message"] != "No campaign exists for this email." {
		t.Fatalf("swapped access %#v %s", payload["message"], raw)
	}
	next := signRecipient(t, env, replacementEmail)
	if status, payload, raw := next.do(http.MethodGet, "/api/v1/recipient/campaigns/"+campaignID, "", false); status != http.StatusOK || payload["canChoose"] != true {
		t.Fatalf("replacement access %d %#v %s", status, payload["canChoose"], raw)
	}
	_ = companyID
}

func TestLateJoinerSelection(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, low, _ := liveCampaign(t, "late-gift")
	fresh(t, env, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK {
		t.Fatal(raw)
	}
	person := createPerson(t, owner, base, "late", low)
	if _, err := testPool.Exec(context.Background(), `UPDATE platform_settings SET value = jsonb_set(value, '{individualPaise}', to_jsonb(20000::bigint)) WHERE key='commercial_pricing'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = finance.InstallLocalFixture(context.Background(), testPool, "test") })
	var email string
	if err := testPool.QueryRow(context.Background(), `SELECT email_normalized FROM recipients WHERE id=$1::uuid`, person).Scan(&email); err != nil {
		t.Fatal(err)
	}
	previewBody := fmt.Sprintf(`{"members":[{"recipientId":"%s","bandId":"%s"}]}`, person, low)
	status, preview, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners/preview", previewBody, true)
	if status != http.StatusOK {
		t.Fatalf("preview %d %s", status, raw)
	}
	add := fmt.Sprintf(`{"version":%d,"confirm":true,"calculationRevision":"%s","members":[{"recipientId":"%s","bandId":"%s"}]}`, int(view["version"].(float64)), preview["revision"], person, low)
	status, added, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners", add, "late-gift-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("late %d %s", status, raw)
	}
	pending := env.client(t)
	if status, _, raw = pending.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+email+`"}`, false); status != http.StatusOK {
		t.Fatal(raw)
	}
	if status, payload, raw := pending.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false); status != http.StatusOK || payload["message"] != "No campaign exists for this email." {
		t.Fatalf("pending login %#v %s", payload["message"], raw)
	}
	payQuote(t, owner, base, campaignID, added["openQuote"].(map[string]any)["id"].(string))
	var quoteID string
	var amount int64
	var band *string
	if err := testPool.QueryRow(context.Background(), `
		SELECT fp.quotation_id::text, fp.entitlement_paise, qe.band_id::text
		FROM funded_participations fp
		LEFT JOIN quotation_entitlements qe ON qe.quotation_id = fp.quotation_id AND qe.recipient_id = fp.recipient_id
		WHERE fp.campaign_id=$1::uuid AND fp.recipient_id=$2::uuid AND fp.state='funded'
	`, campaignID, person).Scan(&quoteID, &amount, &band); err != nil {
		t.Fatal(err)
	}
	bandID := low
	if band != nil {
		bandID = *band
	}
	product := insertPoolProduct(t, quoteID, bandID, amount, "physical", "Late hamper "+slug(t.Name()))
	env.clock.Advance(20 * time.Minute)
	funded := signRecipient(t, env, email)
	if status, _, raw = funded.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", confirmBody(product, "", "Lane", "226010"), true); status != http.StatusCreated {
		t.Fatalf("funded late confirm %d %s", status, raw)
	}
	_ = env
}

func TestConcurrentConfirmation(t *testing.T) {
	ensurePins(t)
	env, _, _, campaignID, _, _ := liveCampaign(t, "race")
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	first := insertPoolProduct(t, quoteID, band, amount, "physical", "Race one "+slug(t.Name()))
	second := insertPoolProduct(t, quoteID, band, amount, "physical", "Race two "+slug(t.Name()))
	left := signRecipient(t, env, email)
	right := &apiClient{t: t, base: left.base, cookies: map[string]string{}, csrf: left.csrf}
	for name, value := range left.cookies {
		right.cookies[name] = value
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	raws := make([]string, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		codes[0], _, raws[0] = left.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", confirmBody(first, "", "Lane", "226010"), true)
	}()
	go func() {
		defer wg.Done()
		codes[1], _, raws[1] = right.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", confirmBody(second, "", "Lane", "226010"), true)
	}()
	wg.Wait()
	wins := 0
	for _, code := range codes {
		if code == http.StatusCreated || code == http.StatusOK {
			wins++
		}
	}
	if wins != 1 || scalar(t, `SELECT count(*) FROM gift_orders WHERE campaign_id=$1::uuid`, campaignID) != 1 {
		t.Fatalf("race codes %v orders %d %s | %s", codes, scalar(t, `SELECT count(*) FROM gift_orders WHERE campaign_id=$1::uuid`, campaignID), raws[0], raws[1])
	}
}

func TestOfficeDeliveryRejectsForeignOffice(t *testing.T) {
	ensurePins(t)
	env, owner, _, campaignID, _, _ := liveCampaign(t, "office")
	companyID := companyIDOf(t, owner)
	status, office, raw := owner.do(http.MethodPost, "/api/v1/companies/"+companyID+"/offices", officeJSON("HQ", "226010"), true)
	if status != http.StatusCreated {
		t.Fatalf("office %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET delivery_mode='office', office_id=$2::uuid WHERE id=$1::uuid`, campaignID, office["id"]); err != nil {
		t.Fatal(err)
	}
	email, quoteID, amount, band := fundedRecipient(t, campaignID)
	product := insertPoolProduct(t, quoteID, band, amount, "physical", "Office hamper "+slug(t.Name()))
	recipient := signRecipient(t, env, email)
	foreign := confirmBody(product, "", "Lane", "226010")
	foreign = strings.Replace(foreign, "{", `{"officeId":"00000000-0000-0000-0000-000000000001",`, 1)
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", foreign, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "foreign_office") {
		t.Fatalf("foreign office %d %s", status, raw)
	}
	if status, order, raw := recipient.do(http.MethodPost, "/api/v1/recipient/campaigns/"+campaignID+"/confirm", `{"productId":"`+product+`","delivery":{}}`, true); status != http.StatusCreated || order["deliveryMode"] != "office" || order["address"] != nil {
		t.Fatalf("office confirm %d %#v %s", status, order["deliveryMode"], raw)
	}
}

func ensurePins(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(), `
		INSERT INTO service_pins (pin, locality) VALUES ('226001', 'Local fixture Hazratganj'), ('226010', 'Local fixture Gomti Nagar')
		ON CONFLICT (pin) DO UPDATE SET active = true
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func fundedRecipient(t *testing.T, campaignID string) (email, quoteID string, amount int64, band string) {
	t.Helper()
	var bandID *string
	err := testPool.QueryRow(context.Background(), `
		SELECT r.email_normalized, fp.quotation_id::text, fp.entitlement_paise, qe.band_id::text
		FROM funded_participations fp
		JOIN recipients r ON r.id = fp.recipient_id
		LEFT JOIN quotation_entitlements qe ON qe.quotation_id = fp.quotation_id AND qe.recipient_id = fp.recipient_id
		WHERE fp.campaign_id=$1::uuid AND fp.state='funded'
		ORDER BY r.email_normalized
		LIMIT 1
	`, campaignID).Scan(&email, &quoteID, &amount, &bandID)
	if err != nil {
		t.Fatal(err)
	}
	if bandID != nil {
		band = *bandID
	}
	return email, quoteID, amount, band
}

func insertPoolProduct(t *testing.T, quoteID, band string, amount int64, fulfilment, name string) string {
	t.Helper()
	var id string
	err := testPool.QueryRow(context.Background(), `
		INSERT INTO products (sku, slug, name, description, band_id, campaign_price_paise, fulfilment, bundle_contents, in_stock, active)
		VALUES ($1, $2, $3, 'A test gift', NULLIF($4, '')::uuid, $5, $6, ARRAY['Mug'], true, true)
		RETURNING id::text
	`, "sku-"+slug(name), slug(name), name, band, amount, fulfilment).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(), `
		INSERT INTO quotation_products (quotation_id, product_id, band_id, name, band_label, campaign_price_paise, in_stock)
		VALUES ($1::uuid, $2::uuid, NULLIF($3, '')::uuid, $4, 'Band', $5, true)
	`, quoteID, id, band, name, amount); err != nil {
		t.Fatal(err)
	}
	return id
}

func confirmBody(product, variant, landmark, pin string) string {
	payload, _ := json.Marshal(map[string]any{
		"productId": product,
		"variantId": variant,
		"delivery": map[string]string{
			"name": "Asha Menon", "phone": "9000011111", "line1": "12 Residency", "line2": "",
			"landmark": landmark, "city": "Lucknow", "state": "Uttar Pradesh", "pin": pin,
		},
	})
	return string(payload)
}

func signRecipient(t *testing.T, env authEnv, email string) *apiClient {
	t.Helper()
	client := env.client(t)
	status, _, raw := client.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+email+`"}`, false)
	if status != http.StatusOK {
		t.Fatalf("otp %d %s", status, raw)
	}
	status, payload, raw := client.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false)
	if status != http.StatusOK {
		t.Fatalf("verify %d %s", status, raw)
	}
	if payload["status"] == "no_campaign" {
		return client
	}
	if payload["csrfToken"] == nil && client.csrf == "" {
		t.Fatalf("session %#v", payload)
	}
	return client
}
