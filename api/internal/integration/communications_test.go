//go:build integration

package integration

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminCommunicationsMarkAndHRReadOnly(t *testing.T) {
	ensurePins(t)
	env, owner, base, campaignID, _, _ := liveCampaign(t, "comm")
	companyID := companyIDOf(t, owner)
	promoteAdmin(t, companyID)
	email, _, _, _ := fundedRecipient(t, campaignID)
	var recipientID string
	if err := testPool.QueryRow(t.Context(), `
		SELECT r.id::text FROM recipients r WHERE r.email_normalized=$1
	`, email).Scan(&recipientID); err != nil {
		t.Fatal(err)
	}
	status, page, raw := owner.do(http.MethodGet, "/api/v1/admin/communications?campaignId="+campaignID, "", false)
	if status != http.StatusOK || len(page["items"].([]any)) < 1 {
		t.Fatalf("list %d %s", status, raw)
	}
	key := "invite-" + slug(t.Name())
	status, marked, raw := owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark",
		`{"kind":"invitation","idempotencyKey":"`+key+`"}`, true)
	if status != http.StatusOK || marked["invitationStatus"] != "sent" {
		t.Fatalf("mark invite %d %#v %s", status, marked, raw)
	}
	status, replay, raw := owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark",
		`{"kind":"invitation","idempotencyKey":"`+key+`"}`, true)
	if status != http.StatusOK || replay["repeated"] != true {
		t.Fatalf("replay %d %#v %s", status, replay, raw)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark",
		`{"kind":"invitation"}`, true)
	if status != http.StatusConflict {
		t.Fatalf("duplicate without key %d %s", status, raw)
	}
	status, part, raw := owner.do(http.MethodGet, base+"/campaigns/"+campaignID+"/participation", "", false)
	if status != http.StatusOK {
		t.Fatalf("hr %d %s", status, raw)
	}
	found := false
	for _, row := range part["participants"].([]any) {
		person := row.(map[string]any)
		if person["recipientId"] == recipientID {
			found = true
			if person["invitationStatus"] != "sent" {
				t.Fatalf("hr invitation %#v", person["invitationStatus"])
			}
		}
	}
	if !found {
		t.Fatal("participant missing")
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark", `{"kind":"reminder","idempotencyKey":"rem-`+slug(t.Name())+`"}`, true); status != http.StatusOK {
		t.Fatalf("reminder %d %s", status, raw)
	}
	_, _, csv := owner.do(http.MethodGet, "/api/v1/admin/communications/pending-recipients.csv?campaignId="+campaignID+"&pendingSelection=true", "", false)
	if !strings.Contains(csv, email) || !strings.Contains(csv, "/login/recipient") {
		t.Fatalf("pending csv %q", csv[:min(160, len(csv))])
	}
	foreign := registerCompany(t, env, "comm-foreign-"+slug(t.Name())+"@example.com", "Foreign Comm")
	if status, _, raw = foreign.do(http.MethodPost, "/api/v1/admin/communications/"+campaignID+"/"+recipientID+"/mark", `{"kind":"invitation"}`, true); status != http.StatusForbidden {
		t.Fatalf("foreign mark %d %s", status, raw)
	}
}