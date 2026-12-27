package campaign

import (
	"testing"
	"time"

	"varyaa/api/internal/platform"
)

func TestDefaultDeadlineIsSevenDaysAfterPayment(t *testing.T) {
	payment := time.Date(2026, 1, 20, 4, 30, 0, 0, time.UTC) // 10:00 IST
	got := Project(payment, nil, nil, true)
	if got.SelectionUntil != "2026-01-27" || !got.Estimate {
		t.Fatalf("deadline %#v", got)
	}
	if got.ArrivalFrom != "2026-02-01" || got.ArrivalTo != "2026-02-04" {
		t.Fatalf("arrival %#v", got)
	}
	if got.SelectionUntilLabel != "Employees can choose until 27 Jan 2026" {
		t.Fatalf("label %s", got.SelectionUntilLabel)
	}
	if got.ArrivalLabel != "Estimated arrival 1 Feb 2026 to 4 Feb 2026" {
		t.Fatalf("arrival label %s", got.ArrivalLabel)
	}
	exclusive, err := time.Parse(time.RFC3339, got.DeadlineExclusive)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 1, 28, 0, 0, 0, 0, platform.BusinessLocation)
	if !exclusive.Equal(end) {
		t.Fatalf("exclusive %s want %s", exclusive, end)
	}
}

func TestDeadlineMonthAndYearBoundaries(t *testing.T) {
	month := Project(time.Date(2026, 1, 25, 4, 30, 0, 0, time.UTC), nil, nil, true)
	if month.SelectionUntil != "2026-02-01" || month.ArrivalFrom != "2026-02-06" || month.ArrivalTo != "2026-02-09" {
		t.Fatalf("month %#v", month)
	}
	year := Project(time.Date(2026, 12, 28, 4, 30, 0, 0, time.UTC), nil, nil, true)
	if year.SelectionUntil != "2027-01-04" || year.ArrivalFrom != "2027-01-09" || year.ArrivalTo != "2027-01-12" {
		t.Fatalf("year %#v", year)
	}
}

func TestBusinessYearUsesKolkata(t *testing.T) {
	if BusinessYear(time.Date(2026, 12, 31, 18, 0, 0, 0, time.UTC)) != 2026 {
		t.Fatal("still 2026 in Kolkata")
	}
	if BusinessYear(time.Date(2026, 12, 31, 18, 30, 0, 0, time.UTC)) != 2027 {
		t.Fatal("new year in Kolkata")
	}
}

func TestExplicitDeadlineAndPastDate(t *testing.T) {
	day, ok := ParseDate("2026-03-15")
	if !ok {
		t.Fatal("parse")
	}
	got := Project(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), &day, nil, false)
	if got.SelectionUntil != "2026-03-15" || got.Estimate {
		t.Fatalf("explicit %#v", got)
	}
	if _, ok = ParseDate("2026-02-31"); ok {
		t.Fatal("invalid date accepted")
	}
	now := time.Date(2026, 5, 10, 4, 30, 0, 0, time.UTC)
	past, _ := ParseDate("2026-05-09")
	today, _ := ParseDate("2026-05-10")
	if !DateBeforeToday(past, now) || DateBeforeToday(today, now) {
		t.Fatal("past check")
	}
}

func TestFestiveCutoffWarning(t *testing.T) {
	payment := time.Date(2026, 10, 1, 4, 30, 0, 0, time.UTC)
	cutoff, _ := ParseDate("2026-10-10")
	got := Project(payment, nil, &cutoff, true)
	if got.FestiveWarning == "" || got.SelectionUntil != "2026-10-08" {
		t.Fatalf("warning %#v", got)
	}
	later, _ := ParseDate("2026-10-20")
	quiet := Project(payment, nil, &later, true)
	if quiet.FestiveWarning != "" {
		t.Fatalf("unexpected warning %s", quiet.FestiveWarning)
	}
}

func TestPeriodFilters(t *testing.T) {
	now := time.Date(2026, 4, 2, 4, 30, 0, 0, time.UTC) // Thursday
	week, ok := PeriodStart(now, "week")
	if !ok || week.In(platform.BusinessLocation).Format("2006-01-02") != "2026-03-30" {
		t.Fatalf("week %v", week)
	}
	quarter, ok := PeriodStart(now, "quarter")
	if !ok || quarter.In(platform.BusinessLocation).Format("2006-01-02") != "2026-04-01" {
		t.Fatalf("quarter %v", quarter)
	}
	sunday := time.Date(2026, 3, 1, 4, 30, 0, 0, time.UTC)
	week, ok = PeriodStart(sunday, "week")
	if !ok || week.In(platform.BusinessLocation).Format("2006-01-02") != "2026-02-23" {
		t.Fatalf("sunday week %v", week)
	}
	if _, ok = PeriodStart(now, "yesterday"); ok {
		t.Fatal("unknown period")
	}
}
