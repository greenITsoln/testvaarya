//go:build integration

package integration

import (
	"net/http"
	"sync"
	"testing"
)

func TestAdminAlertOpenAndIsolation(t *testing.T) {
	env, _ := startCompany(t)
	owner := registerCompany(t, env, "alert-owner-"+slug(t.Name())+"@example.com", "Alert Co")
	companyID := companyIDOf(t, owner)
	public := env.client(t)
	if status, _, _ := public.do(http.MethodGet, "/api/v1/admin/alerts", "", false); status != http.StatusUnauthorized {
		t.Fatalf("anonymous alerts %d", status)
	}
	if status, payload, _ := owner.do(http.MethodGet, "/api/v1/admin/alerts", "", false); status != http.StatusForbidden || errorCode(payload) != "forbidden" {
		t.Fatalf("company alerts %d %#v", status, payload)
	}

	entityID := "audit-enquiry-" + slug(t.Name())
	href := "/internal/admin/enquiries"
	if _, err := testPool.Exec(t.Context(), `
		INSERT INTO dashboard_alerts (event_type, entity_type, entity_id, summary, href)
		VALUES ('enquiry.created', 'enquiry', $1, 'New enquiry from Alert Co', $2)
	`, entityID, href); err != nil {
		t.Fatal(err)
	}

	promoteAdmin(t, companyID)
	status, page, raw := owner.do(http.MethodGet, "/api/v1/admin/alerts", "", false)
	if status != http.StatusOK {
		t.Fatalf("admin alerts %d %s", status, raw)
	}
	var alertID string
	for _, row := range page["alerts"].([]any) {
		alert := row.(map[string]any)
		if alert["summary"] == "New enquiry from Alert Co" {
			alertID, _ = alert["id"].(string)
			if alert["href"] != href || alert["eventType"] != "enquiry.created" || alert["read"] != false {
				t.Fatalf("alert row %#v", alert)
			}
		}
	}
	if alertID == "" {
		t.Fatal("enquiry alert missing from admin list")
	}

	readPath := "/api/v1/admin/alerts/" + alertID + "/read"
	if status, payload, _ := owner.do(http.MethodPost, readPath, "", false); status != http.StatusForbidden || errorCode(payload) != "csrf" {
		t.Fatalf("missing csrf %d %#v", status, payload)
	}
	if status, payload, _ := owner.do(http.MethodPost, "/api/v1/admin/alerts/00000000-0000-4000-8000-000000000099/read", "", true); status != http.StatusNotFound || errorCode(payload) != "not_found" {
		t.Fatalf("unknown alert %d %#v", status, payload)
	}

	peers := []*apiClient{owner, cloneClient(owner)}
	codes := make([]int, len(peers))
	var wg sync.WaitGroup
	wg.Add(len(peers))
	for i, peer := range peers {
		go func(i int, peer *apiClient) {
			defer wg.Done()
			codes[i], _, _ = peer.do(http.MethodPost, readPath, "", true)
		}(i, peer)
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusNoContent {
			t.Fatalf("parallel read %d status %d", i, code)
		}
	}
	status, page, raw = owner.do(http.MethodGet, "/api/v1/admin/alerts", "", false)
	if status != http.StatusOK {
		t.Fatalf("reread %d %s", status, raw)
	}
	var seen bool
	for _, row := range page["alerts"].([]any) {
		alert := row.(map[string]any)
		if alert["id"] == alertID {
			seen = true
			if alert["read"] != true || alert["href"] != href {
				t.Fatalf("read alert %#v", alert)
			}
		}
	}
	if !seen {
		t.Fatal("read alert disappeared")
	}
}
