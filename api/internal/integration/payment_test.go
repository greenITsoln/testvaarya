//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"varyaa/api/internal/campaign"
	"varyaa/api/internal/finance"
)

func TestPaymentOrderAndCapture(t *testing.T) {
	env, owner, base, campaignID, quoteID, _ := readyQuote(t, "pay")
	body := `{"quotationId":"` + quoteID + `","amountPaise":1}`
	status, order, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", body, "pay-order-"+slug(t.Name()))
	if status != http.StatusCreated || order["currency"] != "INR" || order["amountPaise"].(float64) != 2_124_000 || order["keyId"] != "local" || order["provider"] != "simulator" {
		t.Fatalf("order %d %#v %s", status, order, raw)
	}
	if strings.Contains(raw, "secret") || strings.Contains(raw, "webhook") {
		t.Fatal("checkout response exposed a secret")
	}
	again, replay, _ := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", body, "pay-order-"+slug(t.Name()))
	if again != http.StatusCreated || replay["providerOrderId"] != order["providerOrderId"] {
		t.Fatalf("replay %d %#v", again, replay["providerOrderId"])
	}
	if scalar(t, `SELECT count(*) FROM payment_operations WHERE quotation_id=$1::uuid AND provider_order_id IS NOT NULL`, quoteID) != 1 {
		t.Fatal("duplicate provider order")
	}
	orderID := order["providerOrderId"].(string)
	confirmBody := `{"providerOrderId":"` + orderID + `","providerPaymentId":"pay_browser","signature":"nope"}`
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/confirm", confirmBody, true); status != http.StatusBadRequest || !strings.Contains(raw, "invalid_signature") {
		t.Fatalf("bad confirm %d %s", status, raw)
	}
	good := env.sim.SignCheckout(orderID, "pay_browser")
	confirmBody = `{"razorpay_order_id":"` + orderID + `","razorpay_payment_id":"pay_browser","razorpay_signature":"` + good + `"}`
	status, pending, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/confirm", confirmBody, true)
	if status != http.StatusOK || pending["status"] != "pending_confirmation" || pending["campaignStatus"] != "awaiting_payment" {
		t.Fatalf("browser success %#v %s", pending, raw)
	}
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='awaiting_payment'`, campaignID) != 1 {
		t.Fatal("browser success activated the campaign")
	}
	forged := []byte(`{"account_id":"acc_local","event":"payment.captured"}`)
	if postWebhook(t, env, forged, "deadbeef", "evt-forged") != http.StatusBadRequest || scalar(t, `SELECT count(*) FROM provider_events WHERE provider_event_id='evt-forged'`) != 0 {
		t.Fatal("forged webhook mutated records")
	}
	authorized, err := env.sim.Emit(orderID, "authorized", "evt-auth")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, authorized.Body, authorized.Signature, authorized.EventID) != http.StatusOK {
		t.Fatal("authorized webhook")
	}
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID) != 0 {
		t.Fatal("authorized payment activated the campaign")
	}
	env.pay.FailNext(fmt.Errorf("temporary"))
	captured, err := env.sim.Emit(orderID, "captured", "evt-pay")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, captured.Body, captured.Signature, captured.EventID) != http.StatusInternalServerError {
		t.Fatal("fault was not returned")
	}
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID) != 0 || scalar(t, `SELECT count(*) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID) != 0 {
		t.Fatal("rolled back payment remained")
	}
	if postWebhook(t, env, captured.Body, captured.Signature, captured.EventID) != http.StatusOK {
		t.Fatal("retry")
	}
	if postWebhook(t, env, captured.Body, captured.Signature, captured.EventID) != http.StatusOK {
		t.Fatal("duplicate event")
	}
	if postWebhook(t, env, captured.Body, captured.Signature, "evt-pay-again") != http.StatusOK {
		t.Fatal("same capture")
	}
	failed, err := env.sim.Emit(orderID, "failed", "evt-fail")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, failed.Body, failed.Signature, failed.EventID) != http.StatusOK {
		t.Fatal("late failure")
	}
	second, err := env.sim.Emit(orderID, "second_capture", "evt-second")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, second.Body, second.Signature, second.EventID) != http.StatusOK {
		t.Fatal("second capture")
	}
	refund, err := env.sim.Emit(orderID, "refund", "evt-refund")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, refund.Body, refund.Signature, refund.EventID) != http.StatusOK {
		t.Fatal("refund")
	}
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID) != 1 {
		t.Fatal("campaign not live")
	}
	if scalar(t, `SELECT count(*) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID) != 1 || scalar(t, `SELECT count(*) FROM payment_captures WHERE quotation_id=$1::uuid AND effective`, quoteID) != 1 {
		t.Fatal("financial credit was duplicated")
	}
	if scalar(t, `SELECT count(*) FROM campaign_activations WHERE campaign_id=$1::uuid`, campaignID) != 1 {
		t.Fatal("activation count")
	}
	if scalar(t, `SELECT count(*) FROM audit_log WHERE action='campaign.activated' AND entity_id=$1`, campaignID) != 1 {
		t.Fatal("audit count")
	}
	if scalar(t, `SELECT count(*) FROM dashboard_alerts WHERE event_type='payment.confirmed' AND entity_id=$1`, campaignID) != 1 {
		t.Fatal("alert count")
	}
	if scalar(t, `SELECT count(*) FROM outbox WHERE event_type='payment.confirmed' AND company_id=(SELECT company_id FROM campaigns WHERE id=$1::uuid)`, campaignID) != 1 {
		t.Fatal("outbox count")
	}
	if scalar(t, `SELECT count(*) FROM payment_exceptions WHERE quotation_id=$1::uuid AND reason='second_capture'`, quoteID) != 1 {
		t.Fatal("second capture was not queued")
	}
	if scalar(t, `SELECT count(*) FROM refund_references`) < 1 {
		t.Fatal("refund reference missing")
	}
	entitlements := scalar(t, `SELECT count(*) FROM quotation_entitlements WHERE quotation_id=$1::uuid`, quoteID)
	if entitlements < 10 || scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid`, campaignID) != entitlements {
		t.Fatalf("entitlements %d", entitlements)
	}
	projected := campaign.Project(env.clock.Now(), nil, nil, false)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/payment", "", false)
	if status != http.StatusOK || view["status"] != "paid" || view["campaignStatus"] != "live" || view["totalPaise"].(float64) != 2_124_000 || view["selectionDeadline"] != projected.DeadlineExclusive {
		t.Fatalf("status %#v %s deadline %s", view, raw, projected.DeadlineExclusive)
	}
	if view["invitationNote"] != "Your recipients will receive their invitations from Varyaa within 24 hours." || !strings.Contains(view["teamMessage"].(string), "You’ll receive a link from Varyaa") {
		t.Fatalf("copy %#v", view["teamMessage"])
	}
	if scalar(t, `SELECT count(*) FROM finance_capabilities WHERE quotation_id=$1::uuid AND revoked_at IS NULL`, quoteID) != 0 {
		t.Fatal("finance authority remained")
	}
}

func TestPaymentExceptionsAndAccess(t *testing.T) {
	env, owner, base, campaignID, quoteID, version := readyQuote(t, "reject")
	companyID := companyIDOf(t, owner)
	other := registerCompany(t, env, "pay-other-"+slug(t.Name())+"@example.com", "Other Pay")
	if status, _, _ := other.do(http.MethodGet, base+"/campaigns/"+campaignID+"/payment", "", false); status != http.StatusNotFound {
		t.Fatalf("cross company %d", status)
	}
	if status, _, _ := env.client(t).do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, false); status != http.StatusUnauthorized {
		t.Fatalf("anonymous %d", status)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE memberships SET role='viewer' WHERE company_id=$1::uuid AND user_id=(SELECT user_id FROM memberships WHERE company_id=$1::uuid LIMIT 1)`, companyID); err != nil {
		t.Fatal(err)
	}
	if status, _, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, true); status != http.StatusForbidden {
		t.Fatalf("viewer %d %s", status, raw)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE memberships SET role='owner' WHERE company_id=$1::uuid`, companyID); err != nil {
		t.Fatal(err)
	}
	fresh(t, env, owner)
	status, order, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "reject-order-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("order %d %s", status, raw)
	}
	orderID := order["providerOrderId"].(string)
	mismatch, err := env.sim.Emit(orderID, "amount_mismatch", "evt-amount")
	if err != nil {
		t.Fatal(err)
	}
	if postWebhook(t, env, mismatch.Body, mismatch.Signature, mismatch.EventID) != http.StatusOK {
		t.Fatal("mismatch webhook")
	}
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID) != 0 || scalar(t, `SELECT count(*) FROM payment_exceptions WHERE reason='wrong_amount' AND quotation_id=$1::uuid`, quoteID) != 1 {
		t.Fatal("amount mismatch applied or was discarded")
	}
	env2, owner2, base2, campaign2, quote2, _ := readyQuote(t, "currency")
	_, order, _ = doKey(t, owner2, http.MethodPost, base2+"/campaigns/"+campaign2+"/checkout/orders", `{"quotationId":"`+quote2+`"}`, "currency-"+slug(t.Name()))
	wrong, err := env2.sim.Emit(order["providerOrderId"].(string), "wrong_currency", "evt-currency")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env2, wrong.Body, wrong.Signature, wrong.EventID)
	if scalar(t, `SELECT count(*) FROM payment_exceptions WHERE reason='wrong_currency' AND quotation_id=$1::uuid`, quote2) != 1 || scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaign2) != 0 {
		t.Fatal("currency")
	}
	env3, owner3, base3, campaign3, quote3, _ := readyQuote(t, "version")
	_, order, _ = doKey(t, owner3, http.MethodPost, base3+"/campaigns/"+campaign3+"/checkout/orders", `{"quotationId":"`+quote3+`"}`, "version-"+slug(t.Name()))
	badVersion, err := env3.sim.Emit(order["providerOrderId"].(string), "wrong_version", "evt-version")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env3, badVersion.Body, badVersion.Signature, badVersion.EventID)
	if scalar(t, `SELECT count(*) FROM payment_exceptions WHERE reason='wrong_version' AND quotation_id=$1::uuid`, quote3) != 1 {
		t.Fatal("version")
	}
	env4, owner4, base4, campaign4, quote4, _ := readyQuote(t, "uncertain")
	env4.sim.FailNextCreate()
	if status, _, raw = doKey(t, owner4, http.MethodPost, base4+"/campaigns/"+campaign4+"/checkout/orders", `{"quotationId":"`+quote4+`"}`, "uncertain-"+slug(t.Name())); status != http.StatusServiceUnavailable || !strings.Contains(raw, "payment_uncertain") {
		t.Fatalf("uncertain %d %s", status, raw)
	}
	if status, _, _ = doKey(t, owner4, http.MethodPost, base4+"/campaigns/"+campaign4+"/checkout/orders", `{"quotationId":"`+quote4+`"}`, "uncertain-again-"+slug(t.Name())); status != http.StatusConflict {
		t.Fatalf("retry uncertain %d", status)
	}
	_ = version
}

func TestPaymentLifecycleEdges(t *testing.T) {
	env, owner, base, campaignID, quoteID, _ := readyQuote(t, "edge")
	companyID := companyIDOf(t, owner)
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET deadline_policy='explicit', explicit_deadline='2030-01-01' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	status, order, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "deadline-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("order %d %s", status, raw)
	}
	event, err := env.sim.Emit(order["providerOrderId"].(string), "captured", "evt-deadline")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env, event.Body, event.Signature, event.EventID)
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID) != 0 || scalar(t, `SELECT count(*) FROM payment_exceptions WHERE reason='invalid_deadline' AND quotation_id=$1::uuid`, quoteID) != 1 {
		t.Fatal("invalid deadline activated access")
	}

	env, owner, base, campaignID, quoteID, version := readyQuote(t, "explicit")
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET deadline_policy='explicit', explicit_deadline='2031-12-01' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	_, order, _ = doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "explicit-"+slug(t.Name()))
	event, err = env.sim.Emit(order["providerOrderId"].(string), "captured", "evt-explicit")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env, event.Body, event.Signature, event.EventID)
	day, _ := campaign.ParseDate("2031-12-01")
	projected := campaign.Project(env.clock.Now(), &day, nil, false)
	status, view, _ := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/payment", "", false)
	if status != http.StatusOK || view["selectionDeadline"] != projected.DeadlineExclusive || view["campaignStatus"] != "live" {
		t.Fatalf("explicit %#v want %s", view["selectionDeadline"], projected.DeadlineExclusive)
	}
	_ = version

	env, owner, base, campaignID, quoteID, version = readyQuote(t, "edit")
	_, order, _ = doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "edit-"+slug(t.Name()))
	orderID := order["providerOrderId"].(string)
	status, campaign, _ := owner.do(http.MethodGet, base+"/campaigns/"+campaignID, "", false)
	if status != http.StatusOK {
		t.Fatal("campaign")
	}
	version = int(campaign["version"].(float64))
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/return-to-draft", fmt.Sprintf(`{"version":%d,"confirm":true}`, version), true); status != http.StatusOK {
		t.Fatalf("edit %d %s", status, raw)
	}
	event, err = env.sim.Emit(orderID, "captured", "evt-late")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env, event.Body, event.Signature, event.EventID)
	if scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='draft'`, campaignID) != 1 || scalar(t, `SELECT count(*) FROM payment_exceptions WHERE quotation_id=$1::uuid AND reason='superseded_quotation'`, quoteID) != 1 || scalar(t, `SELECT count(*) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID) != 0 {
		t.Fatal("late payment was applied to the edited campaign")
	}

	env, owner, base, campaignID, quoteID, _ = readyQuote(t, "race")
	_, order, _ = doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "race-"+slug(t.Name()))
	orderID = order["providerOrderId"].(string)
	status, campaign, _ = owner.do(http.MethodGet, base+"/campaigns/"+campaignID, "", false)
	version = int(campaign["version"].(float64))
	event, err = env.sim.Emit(orderID, "captured", "evt-race")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		postWebhook(t, env, event.Body, event.Signature, event.EventID)
	}()
	go func() {
		defer wg.Done()
		_, _, _ = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/return-to-draft", fmt.Sprintf(`{"version":%d,"confirm":true}`, version), true)
	}()
	wg.Wait()
	live := scalar(t, `SELECT count(*) FROM campaigns WHERE id=$1::uuid AND status='live'`, campaignID)
	credits := scalar(t, `SELECT count(*) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID)
	if live > 1 || credits > 1 || (live == 1 && credits != 1) || (live == 0 && credits != 0) {
		t.Fatalf("race live %d credits %d", live, credits)
	}

	env, owner, base, campaignID, quoteID, _ = readyQuote(t, "finance")
	status, stored, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/quotations/"+quoteID, "", false)
	if status != http.StatusOK {
		t.Fatalf("quote %d %s", status, raw)
	}
	token := strings.TrimPrefix(stored["financePath"].(string), "/pay/")
	public := env.client(t)
	status, finOrder, raw := public.do(http.MethodPost, "/api/v1/finance/"+token+"/checkout/orders", `{}`, false)
	if status != http.StatusCreated || finOrder["amountPaise"].(float64) != 2_124_000 {
		t.Fatalf("finance order %d %s", status, raw)
	}
	if status, _, _ = public.do(http.MethodGet, base+"/campaigns/"+campaignID, "", false); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Fatalf("finance gained a session %d", status)
	}
	paid, err := env.sim.Emit(finOrder["providerOrderId"].(string), "captured", "evt-finance")
	if err != nil {
		t.Fatal(err)
	}
	postWebhook(t, env, paid.Body, paid.Signature, paid.EventID)
	status, receipt, _ := public.do(http.MethodGet, "/api/v1/finance/"+token+"/payment", "", false)
	if status != http.StatusOK || receipt["status"] != "paid" || strings.Contains(fmt.Sprint(receipt), "@") {
		t.Fatalf("finance receipt %#v", receipt)
	}
	if status, _, raw = public.do(http.MethodPost, "/api/v1/finance/"+token+"/checkout/orders", `{}`, false); status == http.StatusCreated {
		t.Fatalf("second finance payment %s", raw)
	}
	_ = companyID
}

func TestConcurrentPayNow(t *testing.T) {
	env, owner, base, campaignID, quoteID, _ := readyQuote(t, "concurrent")
	_ = env
	var wg sync.WaitGroup
	codes := make([]int, 2)
	ids := make([]string, 2)
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			code, body, _ := doKey(t, cloneClient(owner), http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, fmt.Sprintf("concurrent-%s-%d", slug(t.Name()), i))
			codes[i] = code
			if value, ok := body["providerOrderId"].(string); ok {
				ids[i] = value
			}
		}(i)
	}
	wg.Wait()
	created := 0
	for _, code := range codes {
		if code == http.StatusCreated {
			created++
		}
	}
	if created < 1 || scalar(t, `SELECT count(DISTINCT provider_order_id) FROM payment_operations WHERE quotation_id=$1::uuid AND provider_order_id IS NOT NULL`, quoteID) != 1 {
		t.Fatalf("codes %v ids %v", codes, ids)
	}
}

func readyQuote(t *testing.T, name string) (authEnv, *apiClient, string, string, string, int) {
	t.Helper()
	env, _ := startCompany(t)
	if err := finance.InstallLocalFixture(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	ensureBands(t)
	email := name + "-" + slug(t.Name()) + "@example.com"
	owner := registerCompany(t, env, email, "Pay Co "+name)
	companyID := companyIDOf(t, owner)
	base := "/api/v1/companies/" + companyID
	low, high := bandIDs(t)
	occasion := insertOccasion(t, "P12 "+name+" "+slug(t.Name()), "2000-01-01")
	created := createCampaign(t, owner, base, `{"occasionId":"`+occasion+`","name":"Payment `+name+`"}`, "p12-"+name+"-"+slug(t.Name()))
	id := created["id"].(string)
	ids := addRecipients(t, owner, base, low, high)
	version := int(created["version"].(float64))
	status, saved, raw := owner.do(http.MethodPut, base+"/campaigns/"+id+"/participants", `{"version":`+fmt.Sprint(version)+`,"recipientIds":`+jsonIDs(ids[:10])+`}`, true)
	if status != http.StatusOK {
		t.Fatalf("participants %d %s", status, raw)
	}
	version = int(saved["version"].(float64))
	insertProduct(t, "p12-"+name+"-low-a-"+slug(t.Name()), low, true, true)
	insertProduct(t, "p12-"+name+"-low-b-"+slug(t.Name()), low, true, true)
	insertProduct(t, "p12-"+name+"-high-a-"+slug(t.Name()), high, true, true)
	insertProduct(t, "p12-"+name+"-high-b-"+slug(t.Name()), high, true, true)
	fresh(t, env, owner)
	if status, _, raw = owner.do(http.MethodPut, base+"/campaigns/"+id+"/billing", `{"version":`+fmt.Sprint(version)+`,"legalName":"Pay Billing","line1":"1 Road","city":"Lucknow","state":"Uttar Pradesh","pin":"226010","email":"billing@example.com","phone":"9000000099"}`, true); status != http.StatusOK {
		t.Fatalf("billing %d %s", status, raw)
	}
	version++
	status, preview, raw := owner.do(http.MethodGet, base+"/campaigns/"+id+"/billing-preview", "", false)
	if status != http.StatusOK {
		t.Fatalf("preview %d %s", status, raw)
	}
	revision := preview["breakdown"].(map[string]any)["revision"].(string)
	status, quote, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+id+"/submit", `{"version":`+fmt.Sprint(version)+`,"confirm":true,"calculationRevision":"`+revision+`"}`, "p12-submit-"+name+"-"+slug(t.Name()))
	if status != http.StatusCreated || quote["totalPaise"].(float64) != 2_124_000 {
		t.Fatalf("submit %d %s", status, raw)
	}
	return env, owner, base, id, quote["id"].(string), version + 1
}

func postWebhook(t *testing.T, env authEnv, body []byte, signature, eventID string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, env.server.URL+"/api/v1/webhooks/razorpay", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Razorpay-Signature", signature)
	req.Header.Set("X-Razorpay-Event-Id", eventID)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 500 && !strings.Contains(string(raw), "internal") && res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("webhook %d %s", res.StatusCode, raw)
	}
	return res.StatusCode
}
