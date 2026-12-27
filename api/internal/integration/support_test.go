//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

func TestSupportIssuesPrivacyAndAlerts(t *testing.T) {
	env, _ := startCompany(t)
	owner := registerCompany(t, env, "help-owner-"+slug(t.Name())+"@example.com", "Help Co")
	foreign := registerCompany(t, env, "help-other-"+slug(t.Name())+"@example.com", "Other Help")
	companyID := companyIDOf(t, owner)
	otherID := companyIDOf(t, foreign)
	base := "/api/v1/companies/" + companyID

	status, created, raw := owner.do(http.MethodPost, base+"/support/issues", `{"category":"cannot_log_in","message":"HR cannot see the invitations tab today."}`, true)
	if status != http.StatusCreated || !strings.HasPrefix(created["issue"].(map[string]any)["reference"].(string), "SUP-") {
		t.Fatalf("hr create %d %#v %s", status, created["issue"], raw)
	}
	issueID := created["issue"].(map[string]any)["id"].(string)
	if scalar(t, `SELECT count(*) FROM dashboard_alerts WHERE event_type='issue.opened' AND entity_id=$1`, issueID) != 1 {
		t.Fatal("dashboard alert")
	}

	email := "pub-" + slug(t.Name()) + "@example.com"
	status, pub, raw := postPublicSupport(t, env.server.URL, map[string]string{
		"category": "cannot_log_in", "name": "Sam", "email": email, "message": "Cannot sign in with my work email today.",
	})
	if status != http.StatusCreated {
		t.Fatalf("public %d %s", status, raw)
	}
	pubRef := pub["issue"].(map[string]any)["reference"].(string)
	status, pub2, _ := postPublicSupport(t, env.server.URL, map[string]string{
		"category": "cannot_log_in", "name": "Sam", "email": email, "message": "Cannot sign in with my work email today.",
	})
	if status != http.StatusCreated || pub2["issue"].(map[string]any)["reference"] != pubRef {
		t.Fatalf("dedupe %#v", pub2)
	}

	status, _, raw = postPublicSupportMultipart(t, env.server.URL, map[string]string{
		"category": "other", "name": "Bad", "email": "bad@example.com", "message": "Attached plain file for testing.",
	}, []byte("nope"))
	if status != http.StatusUnprocessableEntity || !strings.Contains(raw, "photo") {
		t.Fatalf("bad photo %d %s", status, raw)
	}
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 1}
	status, _, raw = postPublicSupportMultipart(t, env.server.URL, map[string]string{
		"category": "other", "name": "Photo", "email": "photo@example.com", "message": "See the attached image evidence please.",
	}, png)
	if status != http.StatusCreated {
		t.Fatalf("photo %d %s", status, raw)
	}

	promoteAdmin(t, companyID)
	fresh(t, env, owner)
	status, detail, raw := owner.do(http.MethodGet, "/api/v1/admin/support/issues/"+issueID, "", false)
	if status != http.StatusOK || detail["message"] == "" {
		t.Fatalf("admin detail %d %s", status, raw)
	}
	if status, _, raw = foreign.do(http.MethodGet, "/api/v1/admin/support/issues/"+issueID, "", false); status != http.StatusForbidden {
		t.Fatalf("foreign admin %d", status)
	}
	status, _, raw = owner.do(http.MethodPost, "/api/v1/admin/support/issues/"+issueID+"/notes", `{"body":"Followed up by phone."}`, true)
	if status != http.StatusCreated {
		t.Fatalf("note %d %s", status, raw)
	}
	status, otherView, raw := foreign.do(http.MethodGet, "/api/v1/companies/"+otherID+"/support/issues", "", false)
	if status != http.StatusOK {
		t.Fatalf("other list %d %s", status, raw)
	}
	if otherView["employeeOpenCount"] == nil {
		t.Fatalf("other payload %#v", otherView)
	}
	status, hrView, raw := owner.do(http.MethodGet, base+"/support/issues", "", false)
	if status != http.StatusOK || len(hrView["myIssues"].([]any)) < 1 {
		t.Fatalf("company list %d %s", status, raw)
	}
	status, dash, raw := owner.do(http.MethodGet, base+"/dashboard", "", false)
	if status != http.StatusOK || dash["totals"].(map[string]any)["openIssueCount"].(float64) < 1 {
		t.Fatalf("dashboard count %d %#v", status, dash["totals"])
	}
}

func postPublicSupport(t *testing.T, base string, fields map[string]string) (int, map[string]any, string) {
	t.Helper()
	rawBody, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/public/support/login-help", bytes.NewReader(rawBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return res.StatusCode, payload, string(raw)
}

func postPublicSupportMultipart(t *testing.T, base string, fields map[string]string, file []byte) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	part, _ := w.CreateFormFile("photos", "shot.png")
	_, _ = part.Write(file)
	_ = w.Close()
	req, err := http.NewRequest(http.MethodPost, base+"/api/v1/public/support/login-help", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	return res.StatusCode, payload, string(raw)
}