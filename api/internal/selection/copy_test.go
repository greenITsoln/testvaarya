package selection

import (
	"strings"
	"testing"
	"time"

	"varyaa/api/internal/platform"
)

func TestChooseByLabelUsesInclusiveKolkataDay(t *testing.T) {
	deadline := time.Date(2027, 1, 8, 0, 0, 0, 0, platform.BusinessLocation)
	if got := ChooseByLabel(deadline); got != "7 Jan 2027" {
		t.Fatalf("choose-by %s", got)
	}
}

func TestCategoryChipsAndCommitment(t *testing.T) {
	if ShowCategoryChips(5) || !ShowCategoryChips(6) {
		t.Fatal("chips")
	}
	if !CommittedStatus("order_confirmed") || !CommittedStatus("packed") || CommittedStatus("selected") {
		t.Fatal("commitment boundary")
	}
	if StatusLabel("out_for_delivery") != "Out for Delivery" || AreasSentence(nil) == "" {
		t.Fatal("labels")
	}
	if !strings.Contains(InvalidPINMessage, SupportPhone) || ThankYouMessage == "" {
		t.Fatal("copy")
	}
}
