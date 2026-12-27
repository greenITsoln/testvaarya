package selection

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestInvitationMessagePoweredBy(t *testing.T) {
	msg := InvitationMessage("Asha", "Acme", "7 Jan 2027", "http://127.0.0.1:5199/login/recipient")
	if !strings.Contains(msg, "Powered by Varyaa") || !strings.Contains(msg, "Acme") {
		t.Fatalf("invite copy %q", msg)
	}
}

func TestWhatsAppURLEncodes(t *testing.T) {
	href := WhatsAppURL("9000011111", "Hi there & welcome")
	if !strings.HasPrefix(href, "https://wa.me/919000011111?text=") {
		t.Fatalf("prefix %q", href)
	}
	parsed, err := url.Parse(href)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("text") != "Hi there & welcome" {
		t.Fatal("text not encoded/decoded correctly")
	}
}

func TestReminderSlotsClipShortCampaign(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	deadline := now.Add(2 * 24 * time.Hour)
	slots := ReminderSlots(deadline, now, map[int]struct{}{})
	if len(slots) != 1 || slots[0] != 1 {
		t.Fatalf("short campaign slots %#v", slots)
	}
}