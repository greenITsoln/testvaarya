package api

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecoveryHidesPanic(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := withRecovery(logger, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("token raw-session")
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	req = req.WithContext(contextWithRequestID(req.Context(), "req_panic"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "raw-session") || strings.Contains(rec.Body.String(), "goroutine") {
		t.Fatalf("leaked %s", rec.Body.String())
	}
}

func TestLocalClientDoesNotCrossProductionOrPublicAddresses(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", nil)
	req.RemoteAddr = "127.0.0.1:40000"
	req.Header.Set("X-Varyaa-Local-Client", "e2e-worker1")
	t.Setenv("APP_ENV", "development")
	if clientIP(req) != "127.0.0.1#e2e-worker1" {
		t.Fatalf("development loopback %s", clientIP(req))
	}
	req.Header.Set("X-Varyaa-Local-Client", "bad token")
	if clientIP(req) != "127.0.0.1" {
		t.Fatalf("invalid token %s", clientIP(req))
	}
	req.Header.Set("X-Varyaa-Local-Client", "e2e-worker1")
	req.RemoteAddr = "[::1]:40000"
	if clientIP(req) != "::1#e2e-worker1" {
		t.Fatalf("ipv6 loopback %s", clientIP(req))
	}
	req.RemoteAddr = "203.0.113.8:1000"
	if clientIP(req) != "203.0.113.8" {
		t.Fatalf("public address accepted the local header %s", clientIP(req))
	}
	req.RemoteAddr = "127.0.0.1:40000"
	t.Setenv("APP_ENV", "production")
	if clientIP(req) != "127.0.0.1" {
		t.Fatalf("production kept the local header %s", clientIP(req))
	}
}

func TestTimeoutSetsDeadline(t *testing.T) {
	var hasDeadline bool
	handler := withTimeout(time.Second, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, hasDeadline = r.Context().Deadline()
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/livez", nil))
	if !hasDeadline {
		t.Fatal("expected request deadline")
	}
}
