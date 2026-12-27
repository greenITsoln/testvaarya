package selection

import (
	"strings"
	"time"

	"varyaa/api/internal/platform"
)

const (
	NoCampaignMessage = "No campaign exists for this email."
	InclusionMessage  = "Included in your gift collection"
	InvalidPINMessage = "Sorry, we don't deliver to this PIN code yet. Please contact 9511461158."
	ThankYouMessage   = "Thank you for this thoughtful gift. I really appreciate it!"
	ReviewWarning     = "Please review your gift before confirming. Once confirmed, you cannot change your selection unless Varyaa requests a replacement due to an availability issue."
	OfficeSlip        = "Your gift will arrive with an individual name slip."
	DigitalNote       = "Varyaa will arrange this digital gift manually. No home address is needed."
	SupportPhone      = "9511461158"
)

// ChooseByLabel is the inclusive selection day in Asia/Kolkata.
// The stored deadline is the exclusive next midnight.
func ChooseByLabel(deadline time.Time) string {
	shown := deadline.In(platform.BusinessLocation).Add(-time.Second)
	return shown.Format("2 Jan 2006")
}

// AreasSentence lists configured localities. An empty list stays generic.
func AreasSentence(localities []string) string {
	if len(localities) == 0 {
		return "We currently deliver in approved areas."
	}
	return "We currently deliver in " + strings.Join(localities, ", ") + "."
}

// ShowCategoryChips hides chips for a small eligible collection.
func ShowCategoryChips(giftCount int) bool {
	return giftCount >= 6
}

// StatusLabel is the recipient-facing order status.
func StatusLabel(status string) string {
	switch status {
	case "selected":
		return "Selected"
	case "order_confirmed":
		return "Order confirmed"
	case "packed":
		return "Packed"
	case "out_for_delivery":
		return "Out for Delivery"
	case "delivered":
		return "Delivered"
	default:
		return ""
	}
}

// CommittedStatus reports the operational commitment boundary.
func CommittedStatus(status string) bool {
	switch status {
	case "order_confirmed", "packed", "out_for_delivery", "delivered":
		return true
	case "selected":
		return false
	default:
		return false
	}
}
