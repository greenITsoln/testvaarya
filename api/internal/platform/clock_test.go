package platform_test

import (
	"testing"
	"time"

	"varyaa/api/internal/platform"
)

func TestBusinessPresentationUsesKolkata(t *testing.T) {
	instant := time.Date(2026, 12, 26, 16, 30, 0, 0, time.UTC)
	got := platform.Business(instant).Format(time.RFC3339)
	if got != "2026-12-26T22:00:00+05:30" {
		t.Fatalf("presented %s", got)
	}
}
