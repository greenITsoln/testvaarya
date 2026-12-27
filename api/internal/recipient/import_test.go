package recipient

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestFixtureParityBudgetAndInvalidRows(t *testing.T) {
	bands := []bandRef{{ID: "b1500", Label: "INR 1500", AmountPaise: 150000}, {ID: "b2500", Label: "INR 2500", AmountPaise: 250000}}
	csvRows := mustClassify(t, bands, "ten.csv")
	xlsxRows := mustClassify(t, bands, "ten.xlsx")
	if len(csvRows) != 10 || len(xlsxRows) != 10 {
		t.Fatalf("rows csv %d xlsx %d", len(csvRows), len(xlsxRows))
	}
	var total int64
	var fifteen, twenty int
	for i, row := range csvRows {
		if row.Status != statusValid || row.Email != xlsxRows[i].Email || row.AmountPaise != xlsxRows[i].AmountPaise || row.EmployeeID != xlsxRows[i].EmployeeID {
			t.Fatalf("parity row %d %#v %#v", i, row, xlsxRows[i])
		}
		total += row.AmountPaise
		switch row.AmountPaise {
		case 150000:
			fifteen++
		case 250000:
			twenty++
		}
	}
	if fifteen != 8 || twenty != 2 || total != 1_700_000 {
		t.Fatalf("budget 8x1500 2x2500 got %d %d sum %d", fifteen, twenty, total)
	}
	if csvRows[0].EmployeeID != "" || csvRows[1].EmployeeID != "E02" {
		t.Fatalf("optional id %#v", csvRows[0].EmployeeID)
	}

	invalid := mustClassify(t, bands, "invalid.csv")
	xlsxInvalid := mustClassify(t, bands, "invalid.xlsx")
	if len(invalid) != 5 || len(xlsxInvalid) != 5 {
		t.Fatalf("invalid rows %d %d", len(invalid), len(xlsxInvalid))
	}
	if invalid[0].Status != statusValid || invalid[1].Status != statusDuplicate || invalid[2].Status != statusInvalid || invalid[3].Status != statusInvalid || invalid[4].Status != statusDuplicate {
		t.Fatalf("invalid statuses %#v", statuses(invalid))
	}
	if !hasMessage(invalid[1], "Email already exists.") || !hasMessage(invalid[2], "Budget group is required.") || !hasMessage(invalid[3], "Invalid email address.") || !hasMessage(invalid[4], "Duplicate employee ID.") {
		t.Fatalf("messages %#v", invalid)
	}
	if xlsxInvalid[1].Status != statusDuplicate || xlsxInvalid[4].Email != "person5@example.com" {
		t.Fatalf("xlsx invalid %#v", xlsxInvalid)
	}
}

func TestTemplateExampleImportsNothing(t *testing.T) {
	bands := []bandRef{{ID: "b1500", Label: "INR 1500", AmountPaise: 150000}}
	for _, name := range []string{"template.csv", "template.xlsx"} {
		rows := mustClassify(t, bands, name)
		if len(rows) != 1 || rows[0].Status != statusIgnored {
			t.Fatalf("%s %#v", name, rows)
		}
	}
	body, err := TemplateCSV()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse("template.csv", body, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Classify(parsed, bands, nil, nil, nil)
	if err != nil || len(rows) != 1 || rows[0].Status != statusIgnored {
		t.Fatalf("generated csv %#v %v", rows, err)
	}
	book, err := TemplateXLSX()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = Parse("template.xlsx", book, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	rows, err = Classify(parsed, bands, nil, nil, nil)
	if err != nil || len(rows) != 1 || rows[0].Status != statusIgnored {
		t.Fatalf("generated xlsx %#v %v", rows, err)
	}
	near := parsed[0]
	near.Email = "real.person@example.com"
	near.Name = "Real Person"
	near.EmployeeID = "E100"
	rows, err = Classify([]Raw{near}, bands, nil, nil, nil)
	if err != nil || len(rows) != 1 || rows[0].Status != statusValid {
		t.Fatalf("similar row should import %#v %v", rows, err)
	}
}

func TestFileGuards(t *testing.T) {
	if _, err := Parse("empty.csv", nil, DefaultLimits()); err == nil || !strings.Contains(err.Error(), "header") {
		t.Fatalf("empty %v", err)
	}
	if _, err := Parse("missing.csv", []byte("name,email\nA,a@example.com\n"), DefaultLimits()); err == nil || !strings.Contains(err.Error(), "phone") {
		t.Fatalf("missing %v", err)
	}
	header := strings.Join(Headers, ",")
	if _, err := Parse("dup.csv", []byte(header+",employee_id\n"), DefaultLimits()); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("duplicate header %v", err)
	}
	if _, err := Parse("legacy.xls", []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, DefaultLimits()); err == nil || !strings.Contains(err.Error(), "Legacy") {
		t.Fatalf("xls %v", err)
	}
	if _, err := Parse("bad.xlsx", []byte("this is not a workbook"), DefaultLimits()); err == nil || !strings.Contains(err.Error(), "workbook") {
		t.Fatalf("malformed %v", err)
	}
	if _, err := Parse("big.csv", bytes.Repeat([]byte("a"), 32), Limits{MaxUpload: 8}); err == nil || !strings.Contains(err.Error(), "2 MB") {
		t.Fatalf("size %v", err)
	}
	quoted := "employee_id,name,email,phone,budget_group,department,active,band,address_line_1,address_line_2,city,state,pin\nE1,\"Last, First\",a@example.com,9000000001,Crew,,yes,,,,,,\n"
	rows, err := Parse("quoted.csv", []byte(quoted), DefaultLimits())
	if err != nil || len(rows) != 1 || rows[0].Name != "Last, First" {
		t.Fatalf("quoted %#v %v", rows, err)
	}
	formula := strings.Replace(quoted, "Last, First", "=1+1", 1)
	parsed, err := Parse("formula.csv", []byte(formula), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	classified, err := Classify(parsed, nil, nil, nil, nil)
	if err != nil || classified[0].Status != statusInvalid || !hasMessage(classified[0], "spreadsheet formula") {
		t.Fatalf("formula %#v %v", classified, err)
	}
	report, err := ErrorReportCSV(classified)
	if err != nil || !bytes.Contains(report, []byte("'=1+1")) {
		t.Fatalf("report %s", report)
	}
	phone := strings.Replace(fixtureHeader()+"\n", "\n", "\n001,Zero,z@example.com,09000000001,Crew,,yes,,,,,,\n", 1)
	parsed, err = Parse("zeros.csv", []byte(phone), DefaultLimits())
	if err != nil || parsed[0].EmployeeID != "001" || parsed[0].Phone != "09000000001" {
		t.Fatalf("leading zeros %#v %v", parsed, err)
	}
	book := excelize.NewFile()
	sheet := book.GetSheetName(0)
	for i, header := range Headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = book.SetCellStr(sheet, cell, header)
	}
	_ = book.SetCellFormula(sheet, "B2", "1+1")
	for i, value := range []string{"E1", "", "a@example.com", "9000000001", "Crew", "", "yes", "", "", "", "", "", ""} {
		if i == 1 {
			continue
		}
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = book.SetCellStr(sheet, cell, value)
	}
	buf, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = Parse("formula.xlsx", buf.Bytes(), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	classified, err = Classify(parsed, nil, nil, nil, nil)
	if err != nil || classified[0].Status != statusInvalid || !hasMessage(classified[0], "spreadsheet formula") {
		t.Fatalf("xlsx formula %#v %v", classified, err)
	}
}

func TestAddressPinAndExistingDuplicate(t *testing.T) {
	bands := []bandRef{{ID: "b1500", Label: "INR 1500", AmountPaise: 150000}}
	base := "E9,A Person,a@example.com,9000000009,Crew,Design,yes,1500,1 Road,,Lucknow,Uttar Pradesh,226010"
	rows, err := Classify(mustParse(t, fixtureHeader()+"\n"+base+"\n"), bands, nil, nil, func(pin string) (bool, error) {
		return pin == "226010", nil
	})
	if err != nil || rows[0].Status != statusValid || rows[0].PIN != "226010" {
		t.Fatalf("pin %#v %v", rows, err)
	}
	bad := strings.Replace(base, "226010", "000000", 1)
	rows, err = Classify(mustParse(t, fixtureHeader()+"\n"+bad+"\n"), bands, nil, nil, func(string) (bool, error) { return false, nil })
	if err != nil || !hasMessage(rows[0], "Unsupported delivery PIN.") {
		t.Fatalf("bad pin %#v", rows)
	}
	partial := "E9,A Person,a@example.com,9000000009,Crew,,yes,,1 Road,,,,"
	rows, err = Classify(mustParse(t, fixtureHeader()+"\n"+partial+"\n"), bands, nil, nil, nil)
	if err != nil || !hasMessage(rows[0], "Complete the delivery address") {
		t.Fatalf("partial %#v", rows)
	}
	rows, err = Classify(mustParse(t, fixtureHeader()+"\nE2,Other,A@Example.com,9000000002,Crew,,yes,,\n"), bands, map[string]bool{"a@example.com": false}, nil, nil)
	if err != nil || rows[0].Status != statusDuplicate || !strings.Contains(rows[0].Issues[0].Suggestion, "deactivated") {
		t.Fatalf("deactivated %#v %v", rows, err)
	}
	rows, err = Classify(mustParse(t, fixtureHeader()+"\nE2,Other,b@example.com,9000000002,Crew,,maybe,,,,,,\n"), bands, nil, nil, nil)
	if err != nil || !hasMessage(rows[0], "Invalid active status.") {
		t.Fatalf("active %#v", rows)
	}
	rows, err = Classify(mustParse(t, fixtureHeader()+"\n,No Phone,c@example.com,,Crew,,,,,,,,\n"), bands, nil, nil, nil)
	if err != nil || !hasMessage(rows[0], "Phone number is required.") {
		t.Fatalf("phone %#v", rows)
	}
	rows, err = Classify(mustParse(t, fixtureHeader()+"\nE8,Band,d@example.com,9000000008,Crew,,yes,9999,,,,,\n"), bands, nil, nil, nil)
	if err != nil || !hasMessage(rows[0], "Unknown budget band.") {
		t.Fatalf("band %#v", rows)
	}
}

func mustClassify(t *testing.T, bands []bandRef, name string) []PreviewRow {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(name, body, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	rows, err := Classify(parsed, bands, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func mustParse(t *testing.T, body string) []Raw {
	t.Helper()
	rows, err := Parse("fixture.csv", []byte(body), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func fixtureHeader() string {
	return strings.Join(Headers, ",")
}

func hasMessage(row PreviewRow, text string) bool {
	for _, issue := range row.Issues {
		if strings.Contains(issue.Message, text) {
			return true
		}
	}
	return false
}

func statuses(rows []PreviewRow) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.Status
	}
	return out
}

func flatten(rows []PreviewRow) []string {
	var out []string
	for _, row := range rows {
		for _, issue := range row.Issues {
			out = append(out, issue.Message+" "+issue.Value)
		}
	}
	return out
}
