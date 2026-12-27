package db_test

import (
	"strings"
	"testing"

	"varyaa/api/internal/db"
)

func TestEmbeddedMigrationConventions(t *testing.T) {
	sources, err := db.LoadEmbedded()
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 16 ||
		sources[0].Name != "foundation" || sources[1].Name != "identity" || sources[2].Name != "company_access" ||
		sources[3].Name != "catalogue" || sources[4].Name != "recipients" || sources[5].Name != "campaigns" ||
		sources[6].Name != "quotations" || sources[7].Name != "payments" || sources[8].Name != "session_csrf" ||
		sources[9].Name != "participation" || sources[10].Name != "selection" || sources[11].Name != "orders_delivery" ||
		sources[12].Name != "communications" || sources[13].Name != "tax_invoices" || sources[13].Version != 14 ||
		sources[14].Name != "admin_company_notes" || sources[14].Version != 15 ||
		sources[15].Name != "support_issues" || sources[15].Version != 16 {
		t.Fatalf("migration count/order: got %d versions %d–%d names %q…%q",
			len(sources), sources[0].Version, sources[len(sources)-1].Version, sources[0].Name, sources[len(sources)-1].Name)
	}
	body := sources[0].SQL
	for _, needle := range []string{
		"CREATE TABLE users",
		"CREATE TABLE companies",
		"CREATE TABLE memberships",
		"CREATE TABLE sessions",
		"CREATE TABLE consents",
		"CREATE TABLE audit_log",
		"CREATE TABLE file_metadata",
		"CREATE TABLE outbox",
		"paise",
		"Asia/Kolkata",
		"platform_admin",
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("migration missing %s", needle)
		}
	}
	if strings.Contains(body, "CREATE TABLE campaigns") || strings.Contains(body, "CREATE TABLE invoices") {
		t.Fatal("foundation migration includes later-phase tables")
	}
	identity := sources[1].SQL
	for _, needle := range []string{"CREATE TABLE otp_challenges", "CREATE TABLE admin_factors", "CREATE TABLE recovery_codes", "code_hash"} {
		if !strings.Contains(identity, needle) {
			t.Fatalf("identity migration missing %s", needle)
		}
	}
	if strings.Contains(identity, "CREATE TABLE campaigns") {
		t.Fatal("identity migration includes later-phase tables")
	}
	recipients := sources[4].SQL
	for _, needle := range []string{"CREATE TABLE recipients", "CREATE TABLE recipient_import_batches", "CREATE TABLE recipient_import_rows", "email_normalized", "internal_ref"} {
		if !strings.Contains(recipients, needle) {
			t.Fatalf("recipients migration missing %s", needle)
		}
	}
	if strings.Contains(recipients, "CREATE TABLE campaigns") || strings.Contains(recipients, "date_of_birth") {
		t.Fatal("recipients migration includes later-phase or excluded fields")
	}
	drafts := sources[5].SQL
	for _, needle := range []string{"CREATE TABLE campaigns", "campaign_reference_counters", "campaign_participants", "logo_placement_approvals", "paise"} {
		if !strings.Contains(drafts, needle) {
			t.Fatalf("campaign migration missing %s", needle)
		}
	}
	if strings.Contains(drafts, "CREATE TABLE quotes") || strings.Contains(drafts, "razorpay") {
		t.Fatal("campaign migration includes quotation or payment tables")
	}
	adminNotes := sources[14].SQL
	if !strings.Contains(adminNotes, "admin_notes") || !strings.Contains(adminNotes, "ALTER TABLE companies") {
		t.Fatal("admin_company_notes migration must add companies.admin_notes only")
	}
	if strings.Contains(adminNotes, "CREATE TABLE") {
		t.Fatal("admin_company_notes migration must not create new tables")
	}
	supportIssues := sources[15].SQL
	for _, needle := range []string{"CREATE TABLE support_issues", "CREATE TABLE support_issue_attachments", "CREATE TABLE support_issue_notes", "support_reference_counters"} {
		if !strings.Contains(supportIssues, needle) {
			t.Fatalf("support_issues migration missing %s", needle)
		}
	}
}
