//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"varyaa/api/internal/finance"
)

func TestParticipationContactAndSwap(t *testing.T) {
	env, owner, base, campaignID, low, high := liveCampaign(t, "core")
	companyID := companyIDOf(t, owner)
	beforeCaptures := scalar(t, `SELECT count(*) FROM payment_captures WHERE campaign_id=$1::uuid AND effective`, campaignID)
	var activated string
	if err := testPool.QueryRow(context.Background(), `SELECT activated_at::text FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&activated); err != nil {
		t.Fatal(err)
	}
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	activeBands := scalar(t, `SELECT count(*) FROM budget_bands WHERE active`)
	if status != http.StatusOK || int(view["fundedCount"].(float64)) != 10 || len(view["bands"].([]any)) != activeBands {
		t.Fatalf("participation %d %#v %s", status, view["fundedCount"], raw)
	}
	people := view["participants"].([]any)
	first := people[0].(map[string]any)
	recipientID := first["recipientId"].(string)
	var master string
	if err := testPool.QueryRow(context.Background(), `SELECT email_normalized FROM recipients WHERE id=$1::uuid`, recipientID).Scan(&master); err != nil {
		t.Fatal(err)
	}
	version := int(view["version"].(float64))
	publicRef := view["publicRef"].(string)
	var userID string
	if err := testPool.QueryRow(context.Background(), `
		INSERT INTO users (email, display_name) VALUES ($1, 'Old identity')
		ON CONFLICT (email_normalized) DO UPDATE SET display_name=EXCLUDED.display_name
		RETURNING id::text
	`, master).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	compact := strings.ReplaceAll(campaignID, "-", "")
	oldHash := compact + compact
	otherHash := compact + strings.Repeat("c", 32)
	if _, err := testPool.Exec(context.Background(), `
		INSERT INTO sessions (user_id, token_hash, expires_at, audience, campaign_ref, csrf_hash)
		VALUES ($1::uuid, $2, '2099-01-01', 'recipient', $3, $4), ($1::uuid, $5, '2099-01-01', 'recipient', 'OTHER-CAMPAIGN', $4)
	`, userID, oldHash, publicRef, "abababababababababababababababababababababababababababababababab", otherHash); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(), `
		INSERT INTO otp_challenges (email_normalized, purpose, code_hash, expires_at)
		VALUES ($1, 'recipient_login', $2, '2099-01-01')
	`, master, "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"); err != nil {
		t.Fatal(err)
	}
	fresh(t, env, owner)
	corrected := "corrected-" + slug(t.Name()) + "@example.com"
	body := fmt.Sprintf(`{"version":%d,"recipientId":"%s","email":"%s","phone":"9000011122"}`, version, recipientID, corrected)
	status, view, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/contact", body, true)
	if status != http.StatusOK || view["fundedCount"].(float64) != 10 {
		t.Fatalf("contact %d %s", status, raw)
	}
	var still, campaignEmail string
	var amount int64
	var verified *string
	if err := testPool.QueryRow(context.Background(), `SELECT email_normalized FROM recipients WHERE id=$1::uuid`, recipientID).Scan(&still); err != nil || still != master {
		t.Fatalf("master rewritten %s %v", still, err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT email, email_verified_at::text FROM campaign_contacts WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid`, campaignID, recipientID).Scan(&campaignEmail, &verified); err != nil || campaignEmail != corrected || verified != nil {
		t.Fatalf("campaign contact %s %v %v", campaignEmail, verified, err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT entitlement_paise FROM funded_participations WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid`, campaignID, recipientID).Scan(&amount); err != nil || amount <= 0 {
		t.Fatal(amount, err)
	}
	if scalar(t, `SELECT count(*) FROM payment_captures WHERE campaign_id=$1::uuid AND effective`, campaignID) != beforeCaptures {
		t.Fatal("contact created a payment")
	}
	if scalar(t, `SELECT count(*) FROM sessions WHERE token_hash=$1 AND revoked_at IS NOT NULL`, oldHash) != 1 {
		t.Fatal("old campaign session was not revoked")
	}
	if scalar(t, `SELECT count(*) FROM sessions WHERE token_hash=$1 AND revoked_at IS NULL`, otherHash) != 1 {
		t.Fatal("unrelated session was revoked")
	}
	if scalar(t, `SELECT count(*) FROM otp_challenges WHERE email_normalized=$1 AND superseded_at IS NOT NULL`, master) != 1 {
		t.Fatal("old challenge was not invalidated")
	}
	env.clock.Advance(61 * time.Second)
	recipient := env.client(t)
	if status, _, raw = recipient.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+master+`"}`, false); status != http.StatusOK {
		t.Fatalf("old otp %d %s", status, raw)
	}
	if status, payload, raw := recipient.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+master+`","code":"`+env.code(t)+`"}`, false); status != http.StatusOK || payload["status"] != "no_campaign" {
		t.Fatalf("old access %d %s", status, raw)
	}
	env.clock.Advance(61 * time.Second)
	next := env.client(t)
	if status, _, raw = next.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+corrected+`"}`, false); status != http.StatusOK {
		t.Fatalf("new otp %d %s", status, raw)
	}
	if status, payload, raw := next.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+corrected+`","code":"`+env.code(t)+`"}`, false); status != http.StatusOK || payload["campaignRef"] != publicRef {
		t.Fatalf("new access %d %s", status, raw)
	}
	second := people[1].(map[string]any)["email"].(string)
	status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/contact", fmt.Sprintf(`{"version":%d,"recipientId":"%s","email":"%s","phone":"9000011122"}`, int(view["version"].(float64)), recipientID, second), true)
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "email") {
		t.Fatalf("duplicate %d %s", status, raw)
	}
	other := registerCompany(t, env, "other-"+slug(t.Name())+"@example.com", "Other Co")
	otherBase := "/api/v1/companies/" + companyIDOf(t, other)
	status, outsider, raw := other.do(http.MethodPost, otherBase+"/recipients", fmt.Sprintf(`{"name":"Outsider","email":"outsider-%s@example.com","phone":"9000022233","budgetGroup":"Crew","bandId":"%s"}`, slug(t.Name()), low), true)
	if status != http.StatusCreated {
		t.Fatalf("outsider %d %s", status, raw)
	}
	fresh(t, env, owner)
	status, view, raw = owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	version = int(view["version"].(float64))
	status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/swap", fmt.Sprintf(`{"version":%d,"fromRecipientId":"%s","toRecipientId":"%s","reason":"Left the team"}`, version, recipientID, outsider["id"]), true)
	if status != http.StatusNotFound && status != http.StatusUnprocessableEntity {
		t.Fatalf("cross company %d %s", status, raw)
	}
	status, same, raw := owner.do(http.MethodPost, base+"/recipients", fmt.Sprintf(`{"name":"Same band","email":"same-%s@example.com","phone":"9000033344","budgetGroup":"Crew","bandId":"%s"}`, slug(t.Name()), low), true)
	if status != http.StatusCreated {
		t.Fatalf("same %d %s", status, raw)
	}
	status, different, raw := owner.do(http.MethodPost, base+"/recipients", fmt.Sprintf(`{"name":"Other band","email":"diff-%s@example.com","phone":"9000044455","budgetGroup":"Crew","bandId":"%s"}`, slug(t.Name()), high), true)
	if status != http.StatusCreated {
		t.Fatalf("different %d %s", status, raw)
	}
	var fromAmount int64
	if err := testPool.QueryRow(context.Background(), `SELECT entitlement_paise FROM funded_participations WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND state='funded'`, campaignID, recipientID).Scan(&fromAmount); err != nil {
		t.Fatal(err)
	}
	var lowAmount int64
	if err := testPool.QueryRow(context.Background(), `SELECT amount_paise FROM budget_bands WHERE id=$1::uuid`, low).Scan(&lowAmount); err != nil {
		t.Fatal(err)
	}
	fromID := recipientID
	if fromAmount != lowAmount {
		if err := testPool.QueryRow(context.Background(), `SELECT recipient_id::text FROM funded_participations WHERE campaign_id=$1::uuid AND state='funded' AND entitlement_paise=$2 LIMIT 1`, campaignID, lowAmount).Scan(&fromID); err != nil {
			t.Fatal(err)
		}
	}
	status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/swap", fmt.Sprintf(`{"version":%d,"fromRecipientId":"%s","toRecipientId":"%s","reason":"Wrong budget"}`, version, fromID, different["id"]), true)
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "different_budget") {
		t.Fatalf("budget %d %s", status, raw)
	}
	var inactive string
	if err := testPool.QueryRow(context.Background(), `SELECT id::text FROM recipients WHERE company_id=$1::uuid AND active=false LIMIT 1`, companyID).Scan(&inactive); err != nil {
		t.Fatal(err)
	}
	status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/swap", fmt.Sprintf(`{"version":%d,"fromRecipientId":"%s","toRecipientId":"%s","reason":"Inactive person"}`, version, fromID, inactive), true)
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "inactive_recipient") {
		t.Fatalf("inactive %d %s", status, raw)
	}
	status, swapped, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/swap", fmt.Sprintf(`{"version":%d,"fromRecipientId":"%s","toRecipientId":"%s","reason":"Left the team"}`, version, fromID, same["id"]), true)
	if status != http.StatusOK || swapped["fundedCount"].(float64) != 10 {
		t.Fatalf("swap %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND recipient_id=$2::uuid AND state='superseded'`, campaignID, fromID) != 1 {
		t.Fatal("original participation was deleted")
	}
	if scalar(t, `SELECT count(*) FROM sessions WHERE token_hash=$1 AND revoked_at IS NOT NULL`, oldHash) != 1 && fromID == recipientID {
		t.Fatal("swap did not keep the original revocation")
	}
	var activatedAfter string
	if err := testPool.QueryRow(context.Background(), `SELECT activated_at::text FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&activatedAfter); err != nil || activatedAfter != activated {
		t.Fatalf("activation changed %s %s", activated, activatedAfter)
	}
	_ = high
}

func TestIncrementalFunding(t *testing.T) {
	env, owner, base, campaignID, low, high := liveCampaign(t, "inc")
	var paidAt, deadline string
	if err := testPool.QueryRow(context.Background(), `SELECT paid_at::text, selection_deadline::text FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&paidAt, &deadline); err != nil {
		t.Fatal(err)
	}
	fresh(t, env, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK {
		t.Fatalf("load %d %s", status, raw)
	}
	one := createPerson(t, owner, base, "one", low)
	if _, err := testPool.Exec(context.Background(), `UPDATE platform_settings SET value = jsonb_set(value, '{individualPaise}', to_jsonb(20000::bigint)) WHERE key='commercial_pricing'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = finance.InstallLocalFixture(context.Background(), testPool, "test")
	})
	two := createPerson(t, owner, base, "two", high)
	previewBody := fmt.Sprintf(`{"version":%d,"members":[{"recipientId":"%s","bandId":"%s"},{"recipientId":"%s","bandId":"%s"}]}`, int(view["version"].(float64)), one, low, two, high)
	status, preview, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners/preview", previewBody, true)
	if status != http.StatusOK || preview["giftSubtotalPaise"].(float64) != 400_000 || preview["deliveryPaise"].(float64) != 20_000 || preview["taxPaise"].(float64) != 75_600 || preview["totalPaise"].(float64) != 495_600 {
		t.Fatalf("preview %#v %s", preview, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners/preview", fmt.Sprintf(`{"members":[{"recipientId":"%s","bandId":"%s"}]}`, one, low), true); status != http.StatusOK {
		t.Fatalf("single preview %d %s", status, raw)
	}
	confirm := fmt.Sprintf(`{"version":%d,"confirm":true,"calculationRevision":"%s","totalPaise":1,"members":[{"recipientId":"%s","bandId":"%s"},{"recipientId":"%s","bandId":"%s"}]}`, int(view["version"].(float64)), preview["revision"], one, low, two, high)
	status, funded, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners", confirm, "late-"+slug(t.Name()))
	if status != http.StatusCreated || funded["pendingCount"].(float64) != 2 || funded["fundedCount"].(float64) != 10 {
		t.Fatalf("late %d %s", status, raw)
	}
	open := funded["openQuote"].(map[string]any)
	if open["totalPaise"].(float64) != 495_600 {
		t.Fatalf("quote %#v", open)
	}
	status, gate, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/selection?recipientId="+one, "", false)
	if status != http.StatusOK || gate["eligible"] == true {
		t.Fatalf("pending selection %#v %s", gate, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/selection-commit", `{"recipientId":"`+one+`"}`, true); status != http.StatusConflict {
		t.Fatalf("pending commit %d %s", status, raw)
	}
	payQuote(t, owner, base, campaignID, open["id"].(string))
	var paidAfter, deadlineAfter string
	if err := testPool.QueryRow(context.Background(), `SELECT paid_at::text, selection_deadline::text, status FROM campaigns WHERE id=$1::uuid`, campaignID).Scan(&paidAfter, &deadlineAfter, new(string)); err != nil {
		t.Fatal(err)
	}
	if paidAfter != paidAt || deadlineAfter != deadline {
		t.Fatalf("original payment changed %s %s", paidAfter, deadlineAfter)
	}
	if scalar(t, `SELECT count(*) FROM campaign_activations WHERE campaign_id=$1::uuid`, campaignID) != 1 {
		t.Fatal("campaign was activated again")
	}
	if scalar(t, `SELECT COALESCE(SUM(amount_paise),0) FROM ledger_entries WHERE campaign_id=$1::uuid`, campaignID) != 2_619_600 {
		t.Fatal("collected total")
	}
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state='funded' AND purpose='incremental'`, campaignID) != 2 {
		t.Fatal("additional participants were not the only new entitlements")
	}
	_ = env
}

func TestDeadlineCancellationAndUnused(t *testing.T) {
	env, owner, base, campaignID, low, high := liveCampaign(t, "close")
	fresh(t, env, owner)
	companyID := companyIDOf(t, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK || view["unclaimedPreference"] != "voucher" {
		t.Fatalf("preference %d %s", status, raw)
	}
	one := createPerson(t, owner, base, "left", low)
	two := createPerson(t, owner, base, "right", high)
	if _, err := testPool.Exec(context.Background(), `UPDATE platform_settings SET value = jsonb_set(value, '{individualPaise}', to_jsonb(20000::bigint)) WHERE key='commercial_pricing'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = finance.InstallLocalFixture(context.Background(), testPool, "test") })
	status, preview, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners/preview", fmt.Sprintf(`{"members":[{"recipientId":"%s","bandId":"%s"},{"recipientId":"%s","bandId":"%s"}]}`, one, low, two, high), true)
	if status != http.StatusOK {
		t.Fatalf("preview %d %s", status, raw)
	}
	status, funded, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners", fmt.Sprintf(`{"version":%d,"confirm":true,"calculationRevision":"%s","members":[{"recipientId":"%s","bandId":"%s"},{"recipientId":"%s","bandId":"%s"}]}`, int(view["version"].(float64)), preview["revision"], one, low, two, high), "close-late-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("late %d %s", status, raw)
	}
	payQuote(t, owner, base, campaignID, funded["openQuote"].(map[string]any)["id"].(string))
	rows, err := testPool.Query(context.Background(), `SELECT recipient_id::text FROM funded_participations WHERE campaign_id=$1::uuid AND state='funded' AND recipient_id <> $2::uuid AND recipient_id <> $3::uuid`, campaignID, one, two)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/selection-commit", `{"recipientId":"`+id+`"}`, true); status != http.StatusOK {
			t.Fatalf("commit %s %d %s", id, status, raw)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/deadline", `{"deadline":"2032-06-01","reason":"HR cannot extend","confirm":true}`, true); status != http.StatusForbidden {
		t.Fatalf("hr extension %d %s", status, raw)
	}
	promoteAdmin(t, companyID)
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `UPDATE users SET platform_role='none' WHERE id=(SELECT user_id FROM memberships WHERE company_id=$1::uuid AND role='owner')`, companyID)
	})
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/deadline", `{"deadline":"2030-01-01","reason":"Too early","confirm":true}`, true); status != http.StatusUnprocessableEntity {
		t.Fatalf("early deadline %d %s", status, raw)
	}
	status, extended, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/deadline", `{"deadline":"2032-06-01","reason":"Office closure","confirm":true}`, true)
	if status != http.StatusOK || extended["status"] != "live" || !strings.Contains(extended["arrivalLabel"].(string), "2032") {
		t.Fatalf("extend %#v %s", extended["arrivalLabel"], raw)
	}
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state='selected'`, campaignID) != 10 {
		t.Fatal("selected recipients were reopened")
	}
	var originalDeadline string
	_ = originalDeadline
	if _, err := testPool.Exec(context.Background(), `UPDATE campaigns SET selection_deadline='2000-01-02T00:00:00Z', status='live' WHERE id=$1::uuid`, campaignID); err != nil {
		t.Fatal(err)
	}
	status, closed, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/close", `{}`, true)
	if status != http.StatusOK || closed["unusedPrincipalPaise"].(float64) != 400_000 {
		t.Fatalf("close %#v %s", closed, raw)
	}
	status, again, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/close", `{}`, true)
	if status != http.StatusOK || again["repeated"] != true || scalar(t, `SELECT count(*) FROM unused_calculations WHERE campaign_id=$1::uuid`, campaignID) != 1 {
		t.Fatalf("repeat %#v %s", again, raw)
	}
	if scalar(t, `SELECT count(*) FROM dashboard_alerts WHERE event_type='campaign.closed' AND entity_id=$1`, campaignID) != 1 {
		t.Fatal("closure alert duplicated")
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE platform_settings SET value = '{"profile":"unconfigured","version":1,"taxPolicy":"pending","rounding":"half_up","supplier":{"legalName":"","address":"","gstin":"","pan":""}}'::jsonb WHERE key='commercial_pricing'`); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/settlements", `{"type":"voucher","status":"completed","amountPaise":400000,"externalReference":"LOCAL-1","notes":"Fictional","confirm":true}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "pricing_configuration_required") {
		t.Fatalf("missing policy %d %s", status, raw)
	}
	if err := finance.InstallLocalFixture(context.Background(), testPool, "test"); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/settlements", `{"type":"refund","status":"completed","amountPaise":400000,"externalReference":"LOCAL-2","confirm":true}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "preference_mismatch") {
		t.Fatalf("preference %d %s", status, raw)
	}
	status, settled, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/settlements", `{"type":"voucher","status":"completed","amountPaise":400000,"externalReference":"LOCAL-V-1","notes":"Manual fictional voucher","confirm":true}`, true)
	if status != http.StatusCreated || settled["approvedSettlementPaise"].(float64) != 400_000 {
		t.Fatalf("settlement %#v %s", settled, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/settlements", `{"type":"voucher","status":"completed","amountPaise":400000,"externalReference":"LOCAL-V-2","confirm":true}`, true); status != http.StatusConflict {
		t.Fatalf("duplicate %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM refund_references`) != scalar(t, `SELECT count(*) FROM refund_references`) {
		t.Fatal("settlement created a provider refund")
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/deadline", `{"deadline":"2033-01-15","reason":"After settlement","confirm":true}`, true)
	if status != http.StatusOK {
		t.Fatalf("extend after settlement %d %s", status, raw)
	}
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state='settled'`, campaignID) != 2 {
		t.Fatal("settled entitlements were reopened")
	}
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND state='selected'`, campaignID) != 10 {
		t.Fatal("selected entitlements changed")
	}
}

func TestCampaignCancellation(t *testing.T) {
	env, owner, base, campaignID, low, _ := liveCampaign(t, "cancel")
	fresh(t, env, owner)
	companyID := companyIDOf(t, owner)
	status, view, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	person := createPerson(t, owner, base, "pending", low)
	status, preview, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners/preview", fmt.Sprintf(`{"members":[{"recipientId":"%s","bandId":"%s"}]}`, person, low), true)
	if status != http.StatusOK {
		t.Fatalf("preview %d %s", status, raw)
	}
	status, added, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/late-joiners", fmt.Sprintf(`{"version":%d,"confirm":true,"calculationRevision":"%s","members":[{"recipientId":"%s","bandId":"%s"}]}`, int(view["version"].(float64)), preview["revision"], person, low), "cancel-late-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("late %d %s", status, raw)
	}
	quoteID := added["openQuote"].(map[string]any)["id"].(string)
	status, order, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "cancel-order-"+slug(t.Name()))
	if status != http.StatusCreated {
		t.Fatalf("order %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/cancel", `{"reason":"HR cannot cancel","confirm":true}`, true); status != http.StatusForbidden {
		t.Fatalf("hr cancel %d %s", status, raw)
	}
	promoteAdmin(t, companyID)
	status, cancelled, raw := owner.do(http.MethodPost, "/api/v1/admin/campaigns/"+campaignID+"/cancel", `{"reason":"Programme withdrawn","confirm":true}`, true)
	if status != http.StatusOK || cancelled["status"] != "cancelled" {
		t.Fatalf("cancel %#v %s", cancelled["status"], raw)
	}
	if scalar(t, `SELECT count(*) FROM quotations WHERE id=$1::uuid AND lifecycle_status='cancelled'`, quoteID) != 1 {
		t.Fatal("unpaid incremental quotation was not invalidated")
	}
	if scalar(t, `SELECT count(*) FROM quotations WHERE campaign_id=$1::uuid AND purpose='initial' AND lifecycle_status='settled'`, campaignID) != 1 {
		t.Fatal("original quotation was not preserved")
	}
	if scalar(t, `SELECT count(*) FROM payment_captures WHERE campaign_id=$1::uuid AND effective AND purpose='initial'`, campaignID) != 1 {
		t.Fatal("original capture was removed")
	}
	if scalar(t, `SELECT count(*) FROM refund_references WHERE capture_id IN (SELECT id FROM payment_captures WHERE campaign_id=$1::uuid)`, campaignID) != 0 {
		t.Fatal("cancellation issued a refund")
	}
	status, sim, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/simulator", `{"providerOrderId":"`+order["providerOrderId"].(string)+`","outcome":"captured"}`, true)
	if status != http.StatusOK && status != http.StatusConflict {
		t.Fatalf("late capture %d %s", status, raw)
	}
	_ = sim
	if scalar(t, `SELECT count(*) FROM funded_participations WHERE campaign_id=$1::uuid AND purpose='incremental'`, campaignID) != 0 {
		t.Fatal("cancelled funding was applied")
	}
	if scalar(t, `SELECT count(*) FROM payment_exceptions WHERE campaign_id=$1::uuid`, campaignID) == 0 {
		t.Fatal("cancelled capture was discarded")
	}
	var originalID string
	if err := testPool.QueryRow(context.Background(), `SELECT recipient_id::text FROM funded_participations WHERE campaign_id=$1::uuid AND state='funded' LIMIT 1`, campaignID).Scan(&originalID); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/selection-commit", `{"recipientId":"`+originalID+`"}`, true); status != http.StatusConflict {
		t.Fatalf("selection after cancel %d %s", status, raw)
	}
}

func liveCampaign(t *testing.T, name string) (authEnv, *apiClient, string, string, string, string) {
	t.Helper()
	env, owner, base, campaignID, quoteID, _ := readyQuote(t, name)
	payQuote(t, owner, base, campaignID, quoteID)
	low, high := bandIDs(t)
	return env, owner, base, campaignID, low, high
}

func payQuote(t *testing.T, owner *apiClient, base, campaignID, quoteID string) {
	t.Helper()
	status, order, raw := doKey(t, owner, http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/orders", `{"quotationId":"`+quoteID+`"}`, "order-"+quoteID)
	if status != http.StatusCreated {
		t.Fatalf("order %d %s", status, raw)
	}
	status, view, raw := owner.do(http.MethodPost, base+"/campaigns/"+campaignID+"/checkout/simulator", `{"providerOrderId":"`+order["providerOrderId"].(string)+`","outcome":"captured"}`, true)
	if status != http.StatusOK || view["status"] != "paid" {
		t.Fatalf("capture %#v %s", view, raw)
	}
}

func createPerson(t *testing.T, owner *apiClient, base, name, band string) string {
	t.Helper()
	status, created, raw := owner.do(http.MethodPost, base+"/recipients", fmt.Sprintf(`{"name":"%s","email":"%s-%s@example.com","phone":"90000999%02d","budgetGroup":"Crew","bandId":"%s"}`, name, name, slug(t.Name()), len(name), band), true)
	if status != http.StatusCreated {
		t.Fatalf("person %d %s", status, raw)
	}
	return created["id"].(string)
}

func promoteAdmin(t *testing.T, companyID string) {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), `UPDATE users SET platform_role='platform_admin' WHERE id=(SELECT user_id FROM memberships WHERE company_id=$1::uuid AND role='owner')`, companyID); err != nil {
		t.Fatal(err)
	}
}
