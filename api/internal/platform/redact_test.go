package platform_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"varyaa/api/internal/platform"
)

func TestMetadataDropsSecrets(t *testing.T) {
	clean := platform.Metadata(map[string]any{
		"source":   "foundation",
		"password": "hunter2",
		"otp":      "123456",
		"token":    "raw-session",
		"nested": map[string]any{
			"address": "42 Secret Lane",
			"note":    "postgresql://varyaa:varyaa_local@localhost:5432/varyaa",
		},
	})
	encoded := strings.ToLower(mustJSON(clean))
	for _, secret := range []string{"hunter2", "123456", "raw-session", "42 secret lane", "varyaa_local"} {
		if strings.Contains(encoded, secret) {
			t.Fatalf("metadata kept %s in %s", secret, encoded)
		}
	}
	if clean["source"] != "foundation" {
		t.Fatalf("source dropped: %#v", clean)
	}
}

func TestLogRedactsConnectionSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: platform.ReplaceAttr}))
	logger.Info("startup",
		"password", "hunter2",
		"database_url", "postgresql://varyaa:varyaa_local@localhost:5432/varyaa",
		"detail", "postgresql://varyaa:varyaa_local@localhost:5432/varyaa",
	)
	text := buf.String()
	if strings.Contains(text, "hunter2") || strings.Contains(text, "varyaa_local") {
		t.Fatalf("log leaked secret: %s", text)
	}
	if !strings.Contains(text, "[redacted]") || !strings.Contains(text, "redacted:redacted@") {
		t.Fatalf("log was not redacted: %s", text)
	}
}

func mustJSON(value map[string]any) string {
	parts := make([]string, 0, len(value))
	for key, item := range value {
		parts = append(parts, key+"="+stringify(item))
	}
	return strings.Join(parts, ";")
}

func stringify(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		return mustJSON(typed)
	default:
		return ""
	}
}
