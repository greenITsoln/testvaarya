package api_test

import (
	"testing"

	"varyaa/api"
)

func TestBrowserOriginsAllowlist(t *testing.T) {
	origins := api.NewBrowserOrigins([]string{"https://varyaa.com", "https://www.varyaa.com"})
	if !origins.Allows("https://varyaa.com") || origins.Allows("https://evil.example") {
		t.Fatal("allowlist mismatch")
	}
	if !origins.Allows("") {
		t.Fatal("empty origin should be allowed for same-host navigations")
	}
}