package recipient

import "time"

const (
	statusValid     = "valid"
	statusInvalid   = "invalid"
	statusDuplicate = "duplicate"
	statusIgnored   = "ignored"

	batchPreview   = "preview"
	batchConfirmed = "confirmed"
	batchCancelled = "cancelled"
	batchExpired   = "expired"

	actionRead   = "read"
	actionWrite  = "write"
	actionExport = "export"
)

// Headers is the employee template column order.
var Headers = []string{
	"employee_id",
	"name",
	"email",
	"phone",
	"budget_group",
	"department",
	"active",
	"band",
	"address_line_1",
	"address_line_2",
	"city",
	"state",
	"pin",
}

// Limits bound one import file. They are not a cap on recipients stored for a company.
type Limits struct {
	MaxUpload int64
	MaxUnzip  int64
	MaxRows   int
	BatchTTL  time.Duration
}

// DefaultLimits is the local processing budget.
// Upload 2 MB, decompressed workbook 20 MB, 5,000 data rows, preview kept for 24 hours.
func DefaultLimits() Limits {
	return Limits{
		MaxUpload: 2_000_000,
		MaxUnzip:  20_000_000,
		MaxRows:   5_000,
		BatchTTL:  24 * time.Hour,
	}
}

func (l Limits) normalized() Limits {
	out := DefaultLimits()
	if l.MaxUpload > 0 {
		out.MaxUpload = l.MaxUpload
	}
	if l.MaxUnzip > 0 {
		out.MaxUnzip = l.MaxUnzip
	}
	if l.MaxRows > 0 {
		out.MaxRows = l.MaxRows
	}
	if l.BatchTTL > 0 {
		out.BatchTTL = l.BatchTTL
	}
	return out
}

// Input is one manually entered or imported recipient.
type Input struct {
	EmployeeID   string
	Name         string
	Email        string
	Phone        string
	BudgetGroup  string
	Department   string
	Active       *bool
	BandID       string
	Band         string
	AddressLine1 string
	AddressLine2 string
	City         string
	State        string
	PIN          string
}

// Recipient is the HR-facing master record.
// It intentionally has no employee-confirmed private address.
type Recipient struct {
	ID           string    `json:"id"`
	InternalRef  string    `json:"internalRef"`
	EmployeeID   string    `json:"employeeId"`
	Name         string    `json:"name"`
	Email        string    `json:"email"`
	Phone        string    `json:"phone"`
	BudgetGroup  string    `json:"budgetGroup"`
	Department   string    `json:"department"`
	Active       bool      `json:"active"`
	BandID       string    `json:"bandId,omitempty"`
	BandLabel    string    `json:"bandLabel,omitempty"`
	AmountPaise  int64     `json:"amountPaise,omitempty"`
	AddressLine1 string    `json:"addressLine1"`
	AddressLine2 string    `json:"addressLine2"`
	City         string    `json:"city"`
	State        string    `json:"state"`
	PIN          string    `json:"pin"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// ListQuery filters the company directory.
type ListQuery struct {
	Q           string
	Status      string
	BudgetGroup string
	Department  string
	BandID      string
	Page        int
	PageSize    int
	Sort        string
	Order       string
}

// Page is one directory page plus company-wide counts.
type Page struct {
	Items         []Recipient `json:"items"`
	Page          int         `json:"page"`
	PageSize      int         `json:"pageSize"`
	FilteredTotal int         `json:"filteredTotal"`
	Total         int         `json:"total"`
	ActiveCount   int         `json:"activeCount"`
	InactiveCount int         `json:"inactiveCount"`
}

// BandOption is an active platform budget band.
type BandOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	AmountPaise int64  `json:"amountPaise"`
}

// Options lists values the add form can offer.
type Options struct {
	BudgetGroups []string     `json:"budgetGroups"`
	Departments  []string     `json:"departments"`
	Bands        []BandOption `json:"bands"`
}

// Issue is one row-level import problem.
type Issue struct {
	Field      string `json:"field"`
	Value      string `json:"value"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// PreviewRow is one parsed import row.
type PreviewRow struct {
	SourceRow    int     `json:"sourceRow"`
	Status       string  `json:"status"`
	EmployeeID   string  `json:"employeeId"`
	Name         string  `json:"name"`
	Email        string  `json:"email"`
	Phone        string  `json:"phone"`
	BudgetGroup  string  `json:"budgetGroup"`
	Department   string  `json:"department"`
	Active       bool    `json:"active"`
	Band         string  `json:"band,omitempty"`
	BandID       string  `json:"bandId,omitempty"`
	AmountPaise  int64   `json:"amountPaise,omitempty"`
	AddressLine1 string  `json:"addressLine1"`
	AddressLine2 string  `json:"addressLine2"`
	City         string  `json:"city"`
	State        string  `json:"state"`
	PIN          string  `json:"pin"`
	Issues       []Issue `json:"errors"`
}

// Preview is the first import stage. It does not insert master records.
type Preview struct {
	ID        string       `json:"id"`
	Filename  string       `json:"filename"`
	TotalRows int          `json:"totalRows"`
	Valid     int          `json:"valid"`
	Invalid   int          `json:"invalid"`
	Duplicate int          `json:"duplicate"`
	Ignored   int          `json:"ignored"`
	ExpiresAt time.Time    `json:"expiresAt"`
	Rows      []PreviewRow `json:"rows"`
}

// Conflict explains a row rejected again at confirmation.
type Conflict struct {
	SourceRow int    `json:"sourceRow"`
	Field     string `json:"field"`
	Message   string `json:"message"`
}

// ConfirmResult is the committed import summary.
type ConfirmResult struct {
	Imported  int        `json:"imported"`
	Rejected  int        `json:"rejected"`
	Ignored   int        `json:"ignored"`
	Conflicts []Conflict `json:"conflicts"`
}
