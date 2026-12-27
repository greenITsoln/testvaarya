package recipient

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// ErrPINUnconfigured means a supplied PIN cannot be checked because no service area is stored.
var ErrPINUnconfigured = errors.New("delivery pins are not configured")

const (
	maxName       = 120
	maxEmail      = 254
	maxPhone      = 32
	maxGroup      = 80
	maxDepartment = 80
	maxEmployee   = 64
	maxLine       = 120
	maxPlace      = 80
)

var emailPattern = regexp.MustCompile(`^[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}$`)

// Raw is one data row after the header has been mapped.
type Raw struct {
	SourceRow    int
	EmployeeID   string
	Name         string
	Email        string
	Phone        string
	BudgetGroup  string
	Department   string
	Active       string
	Band         string
	AddressLine1 string
	AddressLine2 string
	City         string
	State        string
	PIN          string
}

type bandRef struct {
	ID          string
	Label       string
	AmountPaise int64
}

type directoryIndex struct {
	emails    map[string]bool
	employees map[string]bool
}

type seenKeys struct {
	emails    map[string]struct{}
	employees map[string]struct{}
}

// Classify validates parsed rows against company data and platform bands.
// allow may be nil when no address PIN is present. A non-nil error from allow is returned to the caller.
func Classify(rows []Raw, bands []bandRef, emails, employees map[string]bool, allow func(string) (bool, error)) ([]PreviewRow, error) {
	known := directoryIndex{emails: emails, employees: employees}
	if known.emails == nil {
		known.emails = map[string]bool{}
	}
	if known.employees == nil {
		known.employees = map[string]bool{}
	}
	seen := seenKeys{emails: map[string]struct{}{}, employees: map[string]struct{}{}}
	out := make([]PreviewRow, 0, len(rows))
	for _, row := range rows {
		if rowEmpty(row) {
			continue
		}
		item, err := classifyOne(row, bands, known, &seen, allow)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func classifyOne(row Raw, bands []bandRef, known directoryIndex, seen *seenKeys, allow func(string) (bool, error)) (PreviewRow, error) {
	item := PreviewRow{
		SourceRow:    row.SourceRow,
		EmployeeID:   strings.TrimSpace(row.EmployeeID),
		Name:         strings.TrimSpace(row.Name),
		Email:        strings.TrimSpace(row.Email),
		Phone:        strings.TrimSpace(row.Phone),
		BudgetGroup:  strings.TrimSpace(row.BudgetGroup),
		Department:   strings.TrimSpace(row.Department),
		AddressLine1: strings.TrimSpace(row.AddressLine1),
		AddressLine2: strings.TrimSpace(row.AddressLine2),
		City:         strings.TrimSpace(row.City),
		State:        strings.TrimSpace(row.State),
		PIN:          strings.TrimSpace(row.PIN),
		Issues:       []Issue{},
	}
	if unchangedExample(row) {
		item.Status = statusIgnored
		item.Active = true
		return item, nil
	}
	var issues []Issue
	issues = append(issues, requiredText("name", item.Name, maxName, "Name is required.", "Enter the employee name.")...)
	emailKey := strings.ToLower(item.Email)
	if item.Email == "" {
		issues = append(issues, Issue{Field: "email", Value: item.Email, Message: "Email is required.", Suggestion: "Enter the employee work email."})
	} else if len(emailKey) > maxEmail || !emailPattern.MatchString(emailKey) {
		issues = append(issues, Issue{Field: "email", Value: clip(item.Email), Message: "Invalid email address.", Suggestion: "Use an email such as name@company.com."})
		emailKey = ""
	} else {
		item.Email = emailKey
	}
	if item.Phone == "" {
		issues = append(issues, Issue{Field: "phone", Value: "", Message: "Phone number is required.", Suggestion: "Enter a phone number of 10 to 15 digits."})
	} else if len(item.Phone) > maxPhone || !validPhone(item.Phone) {
		issues = append(issues, Issue{Field: "phone", Value: clip(item.Phone), Message: "Enter a valid phone number.", Suggestion: "Use 10 to 15 digits. Leading zeros are kept."})
	}
	if item.BudgetGroup == "" {
		issues = append(issues, Issue{Field: "budget_group", Value: "", Message: "Budget group is required.", Suggestion: "Enter the group used for budget allocation. Department is not the budget group."})
	} else if len(item.BudgetGroup) > maxGroup || hasControl(item.BudgetGroup) {
		issues = append(issues, Issue{Field: "budget_group", Value: clip(item.BudgetGroup), Message: "Enter a valid budget group.", Suggestion: "Use a short name from your company, such as the group on the template."})
	}
	if len(item.Department) > maxDepartment || hasControl(item.Department) {
		issues = append(issues, Issue{Field: "department", Value: clip(item.Department), Message: "Department is too long.", Suggestion: "Leave department blank or keep it under 80 characters. It is informational only."})
	}
	if len(item.EmployeeID) > maxEmployee || hasControl(item.EmployeeID) {
		issues = append(issues, Issue{Field: "employee_id", Value: clip(item.EmployeeID), Message: "Employee ID is too long.", Suggestion: "Leave employee ID blank to use an internal reference, or shorten the supplied ID."})
	}
	active, activeIssue := parseActive(row.Active)
	item.Active = active
	if activeIssue != nil {
		issues = append(issues, *activeIssue)
	}
	for _, field := range []struct{ name, value string }{
		{"employee_id", item.EmployeeID},
		{"name", item.Name},
		{"email", item.Email},
		{"phone", item.Phone},
		{"budget_group", item.BudgetGroup},
		{"department", item.Department},
		{"band", strings.TrimSpace(row.Band)},
		{"address_line_1", item.AddressLine1},
		{"city", item.City},
		{"state", item.State},
		{"pin", item.PIN},
	} {
		if field.name == "phone" && validPhone(field.value) {
			continue
		}
		if formulaLike(field.value) {
			issues = append(issues, Issue{Field: field.name, Value: clip(field.value), Message: "This value looks like a spreadsheet formula.", Suggestion: "Enter the value as text without a leading =, +, - or @."})
		}
	}
	bandLabel, bandID, bandErr := matchBand(bands, row.Band)
	if bandErr != nil {
		issues = append(issues, *bandErr)
	} else {
		item.Band = bandLabel
		item.BandID = bandID
		for _, band := range bands {
			if band.ID == bandID {
				item.AmountPaise = band.AmountPaise
			}
		}
	}
	if addressStarted(item) {
		if item.AddressLine1 == "" || item.City == "" || item.State == "" || item.PIN == "" {
			issues = append(issues, Issue{Field: "address", Value: "", Message: "Complete the delivery address or leave it blank.", Suggestion: "Home delivery needs address line 1, city, state and PIN. Office delivery does not need an employee address."})
		} else if !pinDigits(item.PIN) {
			issues = append(issues, Issue{Field: "pin", Value: clip(item.PIN), Message: "Unsupported delivery PIN.", Suggestion: "Enter a 6-digit serviceable PIN or leave the address blank."})
		} else if allow != nil {
			ok, err := allow(item.PIN)
			if errors.Is(err, ErrPINUnconfigured) {
				issues = append(issues, Issue{Field: "pin", Value: item.PIN, Message: "Delivery PINs are not configured.", Suggestion: "Leave the address blank, or ask an administrator to configure service areas."})
			} else if err != nil {
				return PreviewRow{}, err
			} else if !ok {
				issues = append(issues, Issue{Field: "pin", Value: item.PIN, Message: "Unsupported delivery PIN.", Suggestion: "Use a PIN in the configured delivery area, or leave the address blank."})
			}
		}
	}
	emailDup := false
	if emailKey != "" && !formulaLike(item.Email) {
		if _, ok := seen.emails[emailKey]; ok {
			emailDup = true
			issues = append(issues, Issue{Field: "email", Value: item.Email, Message: "Email already exists.", Suggestion: "Remove the repeated email from the file."})
		}
		if active, ok := known.emails[emailKey]; ok {
			emailDup = true
			message := "Email already exists."
			suggestion := "Edit the existing recipient instead of importing a second record."
			if !active {
				suggestion = "This recipient is deactivated. Edit or reactivate the existing record. Import does not reactivate or merge it."
			}
			issues = append(issues, Issue{Field: "email", Value: item.Email, Message: message, Suggestion: suggestion})
		}
		seen.emails[emailKey] = struct{}{}
	}
	employeeKey := strings.ToLower(item.EmployeeID)
	employeeDup := false
	if employeeKey != "" && !formulaLike(item.EmployeeID) && len(item.EmployeeID) <= maxEmployee {
		if _, ok := seen.employees[employeeKey]; ok {
			employeeDup = true
			issues = append(issues, Issue{Field: "employee_id", Value: item.EmployeeID, Message: "Duplicate employee ID.", Suggestion: "Keep one row for this employee ID."})
		}
		if active, ok := known.employees[employeeKey]; ok {
			employeeDup = true
			suggestion := "Edit the existing recipient instead of importing a second record."
			if !active {
				suggestion = "This employee ID belongs to a deactivated recipient. Edit or reactivate that record. Import does not overwrite it."
			}
			issues = append(issues, Issue{Field: "employee_id", Value: item.EmployeeID, Message: "Duplicate employee ID.", Suggestion: suggestion})
		}
		seen.employees[employeeKey] = struct{}{}
	}
	item.Issues = issues
	switch {
	case emailDup || employeeDup:
		item.Status = statusDuplicate
	case len(issues) > 0:
		item.Status = statusInvalid
	default:
		item.Status = statusValid
	}
	return item, nil
}

func requiredText(field, value string, max int, missing, suggestion string) []Issue {
	if value == "" {
		return []Issue{{Field: field, Message: missing, Suggestion: suggestion}}
	}
	if len(value) > max || hasControl(value) {
		return []Issue{{Field: field, Value: clip(value), Message: "Enter a shorter " + field + ".", Suggestion: suggestion}}
	}
	return nil
}

func parseActive(value string) (bool, *Issue) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "yes", "y", "true", "1", "active":
		return true, nil
	case "no", "n", "false", "0", "inactive":
		return false, nil
	default:
		display := strings.TrimSpace(value)
		return true, &Issue{Field: "active", Value: clip(display), Message: "Invalid active status.", Suggestion: "Use yes or no. Leave the cell blank to keep the person active."}
	}
}

func matchBand(bands []bandRef, raw string) (string, string, *Issue) {
	raw = strings.TrimSpace(raw)
	if raw == "" || formulaLike(raw) {
		return "", "", nil
	}
	for _, band := range bands {
		if strings.EqualFold(band.ID, raw) || strings.EqualFold(band.Label, raw) {
			return band.Label, band.ID, nil
		}
	}
	number := strings.TrimPrefix(strings.ToUpper(raw), "INR")
	number = strings.TrimSpace(strings.ReplaceAll(number, ",", ""))
	if whole, err := strconv.ParseInt(number, 10, 64); err == nil {
		for _, band := range bands {
			if band.AmountPaise == whole*100 || band.AmountPaise == whole {
				return band.Label, band.ID, nil
			}
		}
	}
	return "", "", &Issue{Field: "band", Value: clip(raw), Message: "Unknown budget band.", Suggestion: "Use an active band amount such as 1500, or leave the band blank."}
}

func unchangedExample(row Raw) bool {
	if strings.TrimSpace(row.EmployeeID) != "EXAMPLE" {
		return false
	}
	if strings.TrimSpace(row.Name) != "EXAMPLE ONLY" {
		return false
	}
	if strings.ToLower(strings.TrimSpace(row.Email)) != "example@example.com" {
		return false
	}
	if strings.TrimSpace(row.Phone) != "9000000000" {
		return false
	}
	if strings.TrimSpace(row.BudgetGroup) != "Team" {
		return false
	}
	if strings.TrimSpace(row.Department) != "" || strings.TrimSpace(row.AddressLine1) != "" || strings.TrimSpace(row.AddressLine2) != "" {
		return false
	}
	if strings.TrimSpace(row.City) != "" || strings.TrimSpace(row.State) != "" || strings.TrimSpace(row.PIN) != "" {
		return false
	}
	if strings.ToLower(strings.TrimSpace(row.Active)) != "yes" {
		return false
	}
	band := strings.TrimSpace(row.Band)
	return band == "1500" || band == "1500.0"
}

func rowEmpty(row Raw) bool {
	parts := []string{row.EmployeeID, row.Name, row.Email, row.Phone, row.BudgetGroup, row.Department, row.Active, row.Band, row.AddressLine1, row.AddressLine2, row.City, row.State, row.PIN}
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			return false
		}
	}
	return true
}

func addressStarted(item PreviewRow) bool {
	return item.AddressLine1 != "" || item.AddressLine2 != "" || item.City != "" || item.State != "" || item.PIN != ""
}

func pinDigits(pin string) bool {
	if len(pin) != 6 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func validPhone(value string) bool {
	digits := 0
	for i, r := range value {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == '+' && i == 0:
		case r == ' ' || r == '-' || r == '(' || r == ')':
		default:
			return false
		}
	}
	return digits >= 10 && digits <= 15
}

func formulaLike(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	switch value[0] {
	case '=', '+', '-', '@':
		return true
	default:
		return false
	}
}

func hasControl(value string) bool {
	for _, r := range value {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

func clip(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 80 {
		return value[:80]
	}
	return value
}

// BandIDFor returns the matched band id stored with a preview row label.
func BandIDFor(bands []bandRef, labelOrRaw string) string {
	_, id, err := matchBand(bands, labelOrRaw)
	if err != nil {
		return ""
	}
	return id
}
