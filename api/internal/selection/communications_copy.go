package selection

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

const poweredByVaryaa = "Powered by Varyaa."

// InvitationMessage is the copy9 invitation template.
func InvitationMessage(name, company, deadlineLabel, loginURL string) string {
	name = strings.TrimSpace(name)
	company = strings.TrimSpace(company)
	return fmt.Sprintf("Hi %s, %s has arranged a gift for you. Choose your gift by %s at %s. %s",
		name, company, deadlineLabel, loginURL, poweredByVaryaa)
}

// ReminderMessage is the copy9 reminder template.
func ReminderMessage(name, deadlineLabel, loginURL string) string {
	name = strings.TrimSpace(name)
	return fmt.Sprintf("Hi %s, your gift selection closes on %s. Please choose your gift here %s. %s",
		name, deadlineLabel, loginURL, poweredByVaryaa)
}

// RecipientLoginURL points at OTP sign-in. The ref query is informational only.
func RecipientLoginURL(webOrigin, publicRef string) string {
	origin := strings.TrimRight(strings.TrimSpace(webOrigin), "/")
	login := origin + "/login/recipient"
	if publicRef == "" {
		return login
	}
	return login + "?ref=" + url.QueryEscape(publicRef)
}

// WhatsAppURL builds a standard wa.me deep link with a prefilled message.
func WhatsAppURL(phoneDigits, message string) string {
	digits := normalizeWhatsAppPhone(phoneDigits)
	if digits == "" {
		return ""
	}
	return "https://wa.me/" + digits + "?text=" + url.QueryEscape(message)
}

func normalizeWhatsAppPhone(phone string) string {
	var digits strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	raw := digits.String()
	switch len(raw) {
	case 0:
		return ""
	case 10:
		return "91" + raw
	default:
		return raw
	}
}

// ReminderSlots returns eligible 7/3/1-day windows for a campaign deadline.
func ReminderSlots(deadline time.Time, now time.Time, sentWindows map[int]struct{}) []int {
	if deadline.IsZero() || !deadline.After(now) {
		return nil
	}
	days := int(deadline.Sub(now).Hours() / 24)
	if days < 0 {
		days = 0
	}
	windows := []int{7, 3, 1}
	out := []int{}
	for _, slot := range windows {
		if days < slot {
			continue
		}
		if _, ok := sentWindows[slot]; ok {
			continue
		}
		out = append(out, slot)
	}
	return out
}

// SuggestedReminderDay picks the nearest eligible manual reminder window.
func SuggestedReminderDay(deadline time.Time, now time.Time, sentWindows map[int]struct{}) int {
	slots := ReminderSlots(deadline, now, sentWindows)
	if len(slots) == 0 {
		return 0
	}
	return slots[len(slots)-1]
}

func deadlineDisplay(deadline time.Time) string {
	if deadline.IsZero() {
		return "the deadline"
	}
	return ChooseByLabel(deadline)
}
