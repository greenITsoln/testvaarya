//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"varyaa/api/internal/area"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/recipient"
)

func TestRecipientDirectoryAndImport(t *testing.T) {
	env, _ := startCompany(t)
	ensureBands(t)
	owner := registerCompany(t, env, "owner-"+slug(t.Name())+"@example.com", "Recipient Co")
	other := registerCompany(t, env, "other-"+slug(t.Name())+"@example.com", "Other Recipient Co")
	companyID := companyIDOf(t, owner)
	otherID := companyIDOf(t, other)
	base := "/api/v1/companies/" + companyID

	if status, payload, _ := owner.do(http.MethodPost, base+"/recipients", `{}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(rawFields(payload), "Name is required") {
		t.Fatalf("missing fields %d %#v", status, payload)
	}
	status, created, raw := owner.do(http.MethodPost, base+"/recipients", `{"name":"  Ada Person  ","email":"  Ada@Example.com ","phone":"09000000001","budgetGroup":" Crew ","department":"Design"}`, true)
	if status != http.StatusCreated {
		t.Fatalf("create %d %s", status, raw)
	}
	if created["employeeId"] != "" || !strings.HasPrefix(created["internalRef"].(string), "R") || created["email"] != "ada@example.com" || created["phone"] != "09000000001" || created["active"] != true {
		t.Fatalf("normalised %#v", created)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/recipients", `{"name":"Ada Two","email":"ADA@example.com","phone":"9000000002","budgetGroup":"Crew","employeeId":"E01"}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "Email already exists") {
		t.Fatalf("duplicate email %d %s", status, raw)
	}
	status, second, raw := owner.do(http.MethodPost, base+"/recipients", `{"name":"Bea Person","email":"bea@example.com","phone":"9000000002","budgetGroup":"Crew","employeeId":"E01"}`, true)
	if status != http.StatusCreated || second["employeeId"] != "E01" {
		t.Fatalf("employee id %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, base+"/recipients", `{"name":"Bea Two","email":"bea2@example.com","phone":"9000000003","budgetGroup":"Crew","employeeId":" e01 "}`, true); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "Duplicate employee ID") {
		t.Fatalf("duplicate employee %d %s", status, raw)
	}
	if status, _, raw = other.do(http.MethodPost, "/api/v1/companies/"+otherID+"/recipients", `{"name":"Ada Elsewhere","email":"ada@example.com","phone":"9000000004","budgetGroup":"Field"}`, true); status != http.StatusCreated {
		t.Fatalf("other company email %d %s", status, raw)
	}
	if status, _, raw = owner.do(http.MethodPost, "/api/v1/companies/"+otherID+"/recipients", `{"name":"Nope","email":"nope@example.com","phone":"9000000005","budgetGroup":"Crew"}`, true); status != http.StatusNotFound || strings.Contains(raw, "Other Recipient") {
		t.Fatalf("cross write %d %s", status, raw)
	}
	id := created["id"].(string)
	status, updated, raw := owner.do(http.MethodPatch, base+"/recipients/"+id, `{"name":"Ada Updated","email":"ada@example.com","phone":"09000000001","budgetGroup":"Crew","department":"Studio"}`, true)
	if status != http.StatusOK || updated["name"] != "Ada Updated" || updated["department"] != "Studio" {
		t.Fatalf("edit %d %#v", status, updated)
	}
	if status, updated, _ = owner.do(http.MethodPost, base+"/recipients/"+id+"/deactivate", `{}`, true); status != http.StatusOK || updated["active"] != false {
		t.Fatalf("deactivate %#v", updated)
	}
	if status, updated, _ = owner.do(http.MethodPost, base+"/recipients/"+id+"/activate", `{}`, true); status != http.StatusOK || updated["active"] != true {
		t.Fatalf("activate %#v", updated)
	}
	if status, page, _ := owner.do(http.MethodGet, base+"/recipients?q=Ada%20Updated", "", false); status != http.StatusOK || page["filteredTotal"].(float64) != 1 || page["total"].(float64) < 2 {
		t.Fatalf("search %#v", page)
	}
	status, _, raw = owner.do(http.MethodGet, base+"/recipients/"+id, "", false)
	if status != http.StatusOK || !strings.Contains(raw, "Ada Updated") {
		t.Fatalf("refresh %d %s", status, raw)
	}

	fresh(t, env, owner)
	status, _, _ = owner.do(http.MethodPost, base+"/team", `{"email":"view-`+slug(t.Name())+`@example.com","role":"viewer"}`, true)
	if status != http.StatusCreated {
		t.Fatalf("viewer invite %d", status)
	}
	viewer := loginMember(t, env, "view-"+slug(t.Name())+"@example.com")
	if status, _, _ = viewer.do(http.MethodGet, base+"/recipients", "", false); status != http.StatusOK {
		t.Fatalf("viewer read %d", status)
	}
	if status, _, _ = viewer.do(http.MethodPost, base+"/recipients", `{"name":"Blocked","email":"blocked@example.com","phone":"9000000091","budgetGroup":"Crew"}`, true); status != http.StatusForbidden {
		t.Fatalf("viewer write %d", status)
	}
	if status, _, _ = viewer.do(http.MethodGet, base+"/recipient-export.csv", "", false); status != http.StatusForbidden {
		t.Fatalf("viewer export %d", status)
	}
	env.clock.Advance(61 * time.Second)
	fresh(t, env, owner)
	if status, _, _ = owner.do(http.MethodPost, base+"/team", `{"email":"hr-`+slug(t.Name())+`@example.com","role":"hr_manager"}`, true); status != http.StatusCreated {
		t.Fatalf("hr invite %d", status)
	}
	hr := loginMember(t, env, "hr-"+slug(t.Name())+"@example.com")
	if status, _, raw = hr.do(http.MethodPost, base+"/recipients", `{"name":"HR Added","email":"hr.added@example.com","phone":"9000000092","budgetGroup":"Night"}`, true); status != http.StatusCreated {
		t.Fatalf("hr create %d %s", status, raw)
	}

	svc := recipient.New(testPool, area.NewFixture([]string{"226010"}), recipient.DefaultLimits())
	var recipientUser string
	if err := testPool.QueryRow(context.Background(), `INSERT INTO users (email, display_name, platform_role) VALUES ($1, 'Gift Person', 'none') RETURNING id::text`, "gift-"+slug(t.Name())+"@example.com").Scan(&recipientUser); err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(context.Background(), `INSERT INTO memberships (company_id, user_id, role, status) VALUES ($1::uuid, $2::uuid, 'recipient', 'active')`, companyID, recipientUser); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.List(context.Background(), recipientUser, companyID, recipient.ListQuery{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("recipient role %v", err)
	}

	if status, _, body := owner.do(http.MethodGet, base+"/recipient-export.csv", "", false); status != http.StatusOK || !strings.Contains(body, "Ada Updated") || strings.Contains(strings.ToLower(body), "address_line") {
		t.Fatalf("export %d %s", status, body)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE users SET platform_role = 'platform_admin' WHERE id = (SELECT user_id FROM memberships WHERE company_id = $1::uuid AND role = 'owner' LIMIT 1)`, companyID); err != nil {
		t.Fatal(err)
	}
	status, _, exportBody := owner.do(http.MethodGet, "/api/v1/admin/companies/"+companyID+"/employees.csv", "", false)
	if status != http.StatusOK || !strings.Contains(exportBody, "name,email,phone") || strings.Contains(exportBody, "Studio") {
		t.Fatalf("admin export %d %s", status, exportBody)
	}
	if _, err := testPool.Exec(context.Background(), `UPDATE users SET platform_role = 'none' WHERE platform_role = 'platform_admin' AND email_normalized LIKE $1`, "%"+slug(t.Name())+"%"); err != nil {
		t.Fatal(err)
	}

	clean := registerCompany(t, env, "clean-"+slug(t.Name())+"@example.com", "Clean Import Co")
	cleanID := companyIDOf(t, clean)
	before := recipientCount(t, cleanID)
	status, preview, raw := uploadRecipients(t, clean, cleanID, "ten.csv", fixture(t, "ten.csv"))
	if status != http.StatusOK || preview["valid"].(float64) != 10 || recipientCount(t, cleanID) != before {
		t.Fatalf("preview csv %d %#v %s", status, preview, raw)
	}
	batchID := preview["id"].(string)
	if status, _, _ = other.do(http.MethodGet, "/api/v1/companies/"+cleanID+"/recipient-imports/"+batchID, "", false); status != http.StatusNotFound {
		t.Fatalf("cross batch %d", status)
	}
	if status, _, raw = other.do(http.MethodGet, "/api/v1/companies/"+cleanID+"/recipient-imports/"+batchID+"/errors.csv", "", false); status != http.StatusNotFound {
		t.Fatalf("cross errors %d %s", status, raw)
	}
	status, result, raw := clean.do(http.MethodPost, "/api/v1/companies/"+cleanID+"/recipient-imports/"+batchID+"/confirm", `{}`, true)
	if status != http.StatusOK || result["imported"].(float64) != 10 || recipientCount(t, cleanID) != 10 {
		t.Fatalf("confirm %d %#v %s count %d", status, result, raw, recipientCount(t, cleanID))
	}
	var sum int64
	if err := testPool.QueryRow(context.Background(), `SELECT COALESCE(SUM(b.amount_paise), 0) FROM recipients r JOIN budget_bands b ON b.id = r.band_id WHERE r.company_id = $1::uuid`, cleanID).Scan(&sum); err != nil || sum != 1_700_000 {
		t.Fatalf("budget sum %d %v", sum, err)
	}
	status, again, _ := clean.do(http.MethodPost, "/api/v1/companies/"+cleanID+"/recipient-imports/"+batchID+"/confirm", `{}`, true)
	if status != http.StatusOK || again["imported"].(float64) != 10 || recipientCount(t, cleanID) != 10 {
		t.Fatalf("repeat %#v count %d", again, recipientCount(t, cleanID))
	}

	xlsxCo := registerCompany(t, env, "xlsx-"+slug(t.Name())+"@example.com", "XLSX Import Co")
	xlsxID := companyIDOf(t, xlsxCo)
	status, preview, raw = uploadRecipients(t, xlsxCo, xlsxID, "ten.xlsx", fixture(t, "ten.xlsx"))
	if status != http.StatusOK || preview["valid"].(float64) != 10 {
		t.Fatalf("xlsx preview %d %#v %s", status, preview, raw)
	}
	status, result, raw = xlsxCo.do(http.MethodPost, "/api/v1/companies/"+xlsxID+"/recipient-imports/"+preview["id"].(string)+"/confirm", `{}`, true)
	if status != http.StatusOK || result["imported"].(float64) != 10 {
		t.Fatalf("xlsx confirm %d %#v %s", status, result, raw)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT COALESCE(SUM(b.amount_paise), 0) FROM recipients r JOIN budget_bands b ON b.id = r.band_id WHERE r.company_id = $1::uuid`, xlsxID).Scan(&sum); err != nil || sum != 1_700_000 {
		t.Fatalf("xlsx budget %d %v", sum, err)
	}

	badCo := registerCompany(t, env, "bad-"+slug(t.Name())+"@example.com", "Invalid Import Co")
	badID := companyIDOf(t, badCo)
	status, preview, raw = uploadRecipients(t, badCo, badID, "invalid.csv", fixture(t, "invalid.csv"))
	if status != http.StatusOK || preview["valid"].(float64) != 1 || preview["invalid"].(float64) != 2 || preview["duplicate"].(float64) != 2 {
		t.Fatalf("invalid csv %#v %s", preview, raw)
	}
	if !strings.Contains(raw, "Email already exists") || !strings.Contains(raw, "Budget group is required") || !strings.Contains(raw, "Invalid email address") || !strings.Contains(raw, "Duplicate employee ID") {
		t.Fatalf("invalid messages %s", raw)
	}
	status, previewX, raw := uploadRecipients(t, badCo, badID, "invalid.xlsx", fixture(t, "invalid.xlsx"))
	if status != http.StatusOK || previewX["valid"].(float64) != preview["valid"].(float64) || previewX["duplicate"].(float64) != 2 {
		t.Fatalf("invalid xlsx %#v %s", previewX, raw)
	}
	if status, _, _ = badCo.do(http.MethodPost, "/api/v1/companies/"+badID+"/recipient-imports/"+preview["id"].(string)+"/confirm", `{}`, true); status != http.StatusUnprocessableEntity || recipientCount(t, badID) != 0 {
		t.Fatalf("unconfirmed mixed %d count %d", status, recipientCount(t, badID))
	}
	status, result, raw = badCo.do(http.MethodPost, "/api/v1/companies/"+badID+"/recipient-imports/"+preview["id"].(string)+"/confirm", `{"acceptValid":true}`, true)
	if status != http.StatusOK || result["imported"].(float64) != 1 || result["rejected"].(float64) != 4 || recipientCount(t, badID) != 1 {
		t.Fatalf("partial %#v %s", result, raw)
	}
	reportStatus, _, report := badCo.do(http.MethodGet, "/api/v1/companies/"+badID+"/recipient-imports/"+preview["id"].(string)+"/errors.csv", "", false)
	if reportStatus != http.StatusOK || !strings.Contains(report, "Email already exists") || strings.Contains(report, otherID) {
		t.Fatalf("report %d %s", reportStatus, report)
	}
	status, templatePreview, raw := uploadRecipients(t, badCo, badID, "template.csv", fixture(t, "template.csv"))
	if status != http.StatusOK || templatePreview["ignored"].(float64) != 1 || templatePreview["valid"].(float64) != 0 {
		t.Fatalf("template %#v %s", templatePreview, raw)
	}
	if status, _, _ = badCo.do(http.MethodPost, "/api/v1/companies/"+badID+"/recipient-imports/"+templatePreview["id"].(string)+"/confirm", `{}`, true); status != http.StatusUnprocessableEntity || recipientCount(t, badID) != 1 {
		t.Fatalf("template confirm %d", status)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "empty.csv", nil); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "header") {
		t.Fatalf("empty %d %s", status, raw)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "missing.csv", []byte("name,email\nA,a@example.com\n")); status != http.StatusUnprocessableEntity {
		t.Fatalf("headers %d %s", status, raw)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "dup.csv", []byte(strings.Join(recipient.Headers, ",")+",employee_id\n")); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "duplicated") {
		t.Fatalf("dup header %d %s", status, raw)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "legacy.xls", []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}); status != http.StatusUnprocessableEntity || !strings.Contains(raw, "Legacy") {
		t.Fatalf("xls %d %s", status, raw)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "bad.xlsx", []byte("not a workbook")); status != http.StatusUnprocessableEntity {
		t.Fatalf("malformed %d %s", status, raw)
	}
	if status, _, raw = uploadRecipients(t, badCo, badID, "big.csv", bytes.Repeat([]byte("a"), 2_000_001)); status != http.StatusRequestEntityTooLarge {
		t.Fatalf("size %d %s", status, raw)
	}

	if _, err := testPool.Exec(context.Background(), `UPDATE recipient_import_batches SET expires_at = now() - interval '1 minute' WHERE id = $1::uuid`, templatePreview["id"]); err != nil {
		t.Fatal(err)
	}
	if status, _, raw = badCo.do(http.MethodPost, "/api/v1/companies/"+badID+"/recipient-imports/"+templatePreview["id"].(string)+"/confirm", `{}`, true); status != http.StatusConflict || !strings.Contains(raw, "expired") {
		t.Fatalf("expired %d %s", status, raw)
	}

	raceCo := registerCompany(t, env, "race-"+slug(t.Name())+"@example.com", "Race Import Co")
	raceID := companyIDOf(t, raceCo)
	csv := strings.Join(recipient.Headers, ",") + "\nE1,One,one-" + slug(t.Name()) + "@example.com,9000000011,Crew,,yes,,,,,,\nE2,Two,two-" + slug(t.Name()) + "@example.com,9000000012,Crew,,yes,,,,,,\n"
	status, preview, raw = uploadRecipients(t, raceCo, raceID, "two.csv", []byte(csv))
	if status != http.StatusOK || preview["valid"].(float64) != 2 {
		t.Fatalf("race preview %#v %s", preview, raw)
	}
	raceBatch := preview["id"].(string)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	imported := make([]float64, 2)
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			code, result, _ := raceCo.do(http.MethodPost, "/api/v1/companies/"+raceID+"/recipient-imports/"+raceBatch+"/confirm", `{}`, true)
			codes[i] = code
			if result["imported"] != nil {
				imported[i] = result["imported"].(float64)
			}
		}(i)
	}
	wg.Wait()
	for _, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("concurrent confirm %d", code)
		}
	}
	if recipientCount(t, raceID) != 2 {
		t.Fatalf("concurrent inserted %d imported %#v", recipientCount(t, raceID), imported)
	}

	failCo := registerCompany(t, env, "fail-"+slug(t.Name())+"@example.com", "Rollback Import Co")
	failID := companyIDOf(t, failCo)
	one := strings.Join(recipient.Headers, ",") + "\nE9,Fail,fail-" + slug(t.Name()) + "@example.com,9000000019,Crew,,yes,,,,,,\n"
	status, preview, raw = uploadRecipients(t, failCo, failID, "one.csv", []byte(one))
	if status != http.StatusOK {
		t.Fatalf("fail preview %s", raw)
	}
	if _, err := testPool.Exec(context.Background(), `
		CREATE OR REPLACE FUNCTION p09_fail_recipient() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'forced recipient failure'; END $$;
		DROP TRIGGER IF EXISTS p09_fail_recipient ON recipients;
		CREATE TRIGGER p09_fail_recipient BEFORE INSERT ON recipients FOR EACH ROW EXECUTE FUNCTION p09_fail_recipient();
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DROP TRIGGER IF EXISTS p09_fail_recipient ON recipients; DROP FUNCTION IF EXISTS p09_fail_recipient();`)
	})
	status, _, raw = failCo.do(http.MethodPost, "/api/v1/companies/"+failID+"/recipient-imports/"+preview["id"].(string)+"/confirm", `{}`, true)
	if status != http.StatusInternalServerError || recipientCount(t, failID) != 0 {
		t.Fatalf("rollback %d %s count %d", status, raw, recipientCount(t, failID))
	}
	if _, err := testPool.Exec(context.Background(), `DROP TRIGGER IF EXISTS p09_fail_recipient ON recipients; DROP FUNCTION IF EXISTS p09_fail_recipient();`); err != nil {
		t.Fatal(err)
	}
	status, result, raw = failCo.do(http.MethodPost, "/api/v1/companies/"+failID+"/recipient-imports/"+preview["id"].(string)+"/confirm", `{}`, true)
	if status != http.StatusOK || result["imported"].(float64) != 1 || recipientCount(t, failID) != 1 {
		t.Fatalf("retry after rollback %#v %s", result, raw)
	}
}

func ensureBands(t *testing.T) {
	t.Helper()
	_, err := testPool.Exec(context.Background(), `
		INSERT INTO budget_bands (label, amount_paise)
		SELECT 'INR 1500', 150000 WHERE NOT EXISTS (SELECT 1 FROM budget_bands WHERE amount_paise = 150000 AND active);
		INSERT INTO budget_bands (label, amount_paise)
		SELECT 'INR 2500', 250000 WHERE NOT EXISTS (SELECT 1 FROM budget_bands WHERE amount_paise = 250000 AND active);
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func recipientCount(t *testing.T, companyID string) int {
	t.Helper()
	var count int
	if err := testPool.QueryRow(context.Background(), `SELECT count(*) FROM recipients WHERE company_id = $1::uuid`, companyID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func uploadRecipients(t *testing.T, client *apiClient, companyID, filename string, body []byte) (int, map[string]any, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(body); err != nil {
		t.Fatal(err)
	}
	_ = writer.Close()
	req, err := http.NewRequest(http.MethodPost, client.base+"/api/v1/companies/"+companyID+"/recipient-imports", &buf)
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

func slug(value string) string {
	return strings.ToLower(strings.ReplaceAll(value, "/", "-"))
}

func rawFields(payload map[string]any) string {
	errBody, _ := payload["error"].(map[string]any)
	fields, _ := errBody["fields"].(map[string]any)
	out := ""
	for _, value := range fields {
		out += value.(string)
	}
	return out
}
