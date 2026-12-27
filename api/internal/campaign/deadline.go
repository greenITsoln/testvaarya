package campaign

import (
	"time"

	"varyaa/api/internal/platform"
)

const (
	TemplateVersion = "packaging-v1"
	UnclaimedLabel  = "If a gift is unclaimed"
)

// Projection is the choose-by date and the estimated arrival window.
// Before payment, Estimate is true and the default deadline is not stored.
type Projection struct {
	SelectionUntil      string `json:"selectionUntil"`
	SelectionUntilLabel string `json:"selectionUntilLabel"`
	ArrivalFrom         string `json:"arrivalFrom"`
	ArrivalTo           string `json:"arrivalTo"`
	ArrivalLabel        string `json:"arrivalLabel"`
	Estimate            bool   `json:"estimate"`
	FestiveWarning      string `json:"festiveWarning,omitempty"`
	DeadlineExclusive   string `json:"deadlineExclusive"`
}

// Project resolves the inclusive selection day.
// The default is seven calendar days after confirmed payment, in Asia/Kolkata.
// The stored instant of that day ends at the next local midnight.
// Arrival is five to eight calendar days after the selection day.
func Project(payment time.Time, explicit *time.Time, cutoff *time.Time, estimate bool) Projection {
	day := selectionDay(payment, explicit)
	arrivalFrom := addDays(day, 5)
	arrivalTo := addDays(day, 8)
	exclusive := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, platform.BusinessLocation).UTC()
	out := Projection{
		SelectionUntil:      day.Format("2006-01-02"),
		SelectionUntilLabel: "Employees can choose until " + formatDay(day),
		ArrivalFrom:         arrivalFrom.Format("2006-01-02"),
		ArrivalTo:           arrivalTo.Format("2006-01-02"),
		ArrivalLabel:        "Estimated arrival " + formatDay(arrivalFrom) + " to " + formatDay(arrivalTo),
		Estimate:            estimate,
		DeadlineExclusive:   exclusive.Format(time.RFC3339),
	}
	if cutoff != nil && !cutoff.IsZero() {
		cut := civil(cutoff.In(platform.BusinessLocation).Date())
		if day.After(cut) || arrivalTo.After(cut) {
			out.FestiveWarning = "Festive cut-off is " + formatDay(cut) + ". Estimated arrival may fall after that cut-off."
		}
	}
	return out
}

func selectionDay(payment time.Time, explicit *time.Time) time.Time {
	if explicit != nil {
		return civil(explicit.In(platform.BusinessLocation).Date())
	}
	local := payment.In(platform.BusinessLocation)
	return addDays(civil(local.Date()), 7)
}

func civil(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 12, 0, 0, 0, platform.BusinessLocation)
}

func addDays(day time.Time, n int) time.Time {
	local := day.In(platform.BusinessLocation)
	return time.Date(local.Year(), local.Month(), local.Day()+n, 12, 0, 0, 0, platform.BusinessLocation)
}

func formatDay(day time.Time) string {
	return day.In(platform.BusinessLocation).Format("2 Jan 2006")
}

// BusinessYear is the Asia/Kolkata calendar year used in campaign references.
func BusinessYear(now time.Time) int {
	return now.In(platform.BusinessLocation).Year()
}

// ParseDate accepts YYYY-MM-DD. The returned time is noon in Asia/Kolkata.
func ParseDate(value string) (time.Time, bool) {
	parsed, err := time.ParseInLocation("2006-01-02", value, platform.BusinessLocation)
	if err != nil {
		return time.Time{}, false
	}
	return civil(parsed.Date()), true
}

// DateBeforeToday reports whether a business date is earlier than today's business date.
func DateBeforeToday(day, now time.Time) bool {
	today := civil(now.In(platform.BusinessLocation).Date())
	return civil(day.In(platform.BusinessLocation).Date()).Before(today)
}

// PeriodStart is the inclusive UTC instant for a dashboard date filter.
func PeriodStart(now time.Time, period string) (*time.Time, bool) {
	local := now.In(platform.BusinessLocation)
	var start time.Time
	switch period {
	case "", "all":
		return nil, true
	case "week":
		weekday := int(local.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		start = time.Date(local.Year(), local.Month(), local.Day()-(weekday-1), 0, 0, 0, 0, platform.BusinessLocation)
	case "month":
		start = time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, platform.BusinessLocation)
	case "quarter":
		quarter := (int(local.Month()) - 1) / 3
		start = time.Date(local.Year(), time.Month(quarter*3+1), 1, 0, 0, 0, 0, platform.BusinessLocation)
	case "six_months":
		back := local.AddDate(0, -6, 0)
		start = time.Date(back.Year(), back.Month(), back.Day(), 0, 0, 0, 0, platform.BusinessLocation)
	case "twelve_months":
		back := local.AddDate(-1, 0, 0)
		start = time.Date(back.Year(), back.Month(), back.Day(), 0, 0, 0, 0, platform.BusinessLocation)
	default:
		return nil, false
	}
	utc := start.UTC()
	return &utc, true
}
