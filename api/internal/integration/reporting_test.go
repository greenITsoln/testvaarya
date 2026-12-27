//go:build integration

package integration

import (
	"net/http"
	"strings"
	"testing"
)

func TestCompanyDashboardAndExports(t *testing.T) {
	env, owner, base, campaignID, _, _ := liveCampaign(t, "dash")
	companyID := companyIDOf(t, owner)
	foreign := registerCompany(t, env, "dash-other-"+slug(t.Name())+"@example.com", "Dash Other")
	otherID := companyIDOf(t, foreign)

	status, dash, raw := owner.do(http.MethodGet, base+"/dashboard", "", false)
	if status != http.StatusOK {
		t.Fatalf("dashboard %d %s", status, raw)
	}
	totals := dash["totals"].(map[string]any)
	if totals["fundedParticipants"].(float64) < 10 {
		t.Fatalf("funded %#v", totals)
	}
	if dash["statusLine"] == "" {
		t.Fatal("status line")
	}
	status, report, raw := owner.do(http.MethodGet, base+"/finance/reports", "", false)
	if status != http.StatusOK {
		t.Fatalf("report %d %s", status, raw)
	}
	row := report["campaigns"].([]any)[0].(map[string]any)
	if row["paidPaise"].(float64) != totals["paidPaise"].(float64) {
		t.Fatalf("paid mismatch dash %v report %v", totals["paidPaise"], row["paidPaise"])
	}
	status, otherDash, raw := foreign.do(http.MethodGet, "/api/v1/companies/"+otherID+"/dashboard", "", false)
	if status != http.StatusOK {
		t.Fatalf("other dash %d %s", status, raw)
	}
	if otherDash["statusLine"] != "Nothing needed from you" || otherDash["needsAttention"] != false || len(otherDash["pendingActions"].([]any)) != 0 {
		t.Fatalf("empty attention %#v", otherDash["statusLine"])
	}
	if status, _, _ = foreign.do(http.MethodGet, base+"/dashboard", "", false); status != http.StatusNotFound {
		t.Fatalf("cross company dashboard %d", status)
	}
	status, _, csvBody := owner.do(http.MethodGet, base+"/exports/payments.csv", "", false)
	if status != http.StatusOK || !strings.Contains(csvBody, "2124000") {
		t.Fatalf("payments csv %d %q", status, csvBody[:min(120, len(csvBody))])
	}
	if strings.Contains(csvBody, "=2124000") {
		t.Fatal("formula injection risk")
	}
	_, _, selBody := owner.do(http.MethodGet, base+"/exports/selections.csv", "", false)
	if strings.Contains(strings.ToLower(selBody), "address") || strings.Contains(selBody, "226010") {
		t.Fatalf("selection export leaked private fields %q", selBody[:min(200, len(selBody))])
	}
	promoteAdmin(t, companyID)
	fresh(t, env, owner)
	status, audit, raw := owner.do(http.MethodGet, "/api/v1/admin/audit?q=campaign", "", false)
	if status != http.StatusOK || audit["total"].(float64) < 1 {
		t.Fatalf("audit %d %#v %s", status, audit["total"], raw)
	}
	if status, _, _ = foreign.do(http.MethodGet, "/api/v1/admin/audit", "", false); status != http.StatusForbidden {
		t.Fatal("foreign audit")
	}
	status, overview, raw := owner.do(http.MethodGet, "/api/v1/admin/overview", "", false)
	if status != http.StatusOK || len(overview["companies"].([]any)) < 1 {
		t.Fatalf("overview %d %s", status, raw)
	}
	_ = campaignID
}