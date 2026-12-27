package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"varyaa/api"
	"varyaa/api/internal/platform"
)

type flipPinger struct {
	fail bool
}

func (f *flipPinger) Ping(context.Context) error {
	if f.fail {
		return errors.New("database password=hunter2 down")
	}
	return nil
}

func TestLivezStaysUpWhenDatabaseIsDown(t *testing.T) {
	srv := api.NewServer(api.ServerDeps{})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)

	live, err := http.Get(ts.URL + "/livez")
	if err != nil {
		t.Fatal(err)
	}
	defer live.Body.Close()
	body, _ := io.ReadAll(live.Body)
	if live.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("livez %d %q", live.StatusCode, body)
	}
	if live.Header.Get("X-Request-ID") == "" {
		t.Fatal("missing request id")
	}

	ready, err := http.Get(ts.URL + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	defer ready.Body.Close()
	readyBody, _ := io.ReadAll(ready.Body)
	if ready.StatusCode != http.StatusServiceUnavailable || string(readyBody) != "unavailable" {
		t.Fatalf("readyz %d %q", ready.StatusCode, readyBody)
	}
	if strings.Contains(string(readyBody), "postgres") || strings.Contains(string(readyBody), "password") {
		t.Fatalf("readyz leaked %q", readyBody)
	}
}

func TestReadinessLossAndRecovery(t *testing.T) {
	db := &flipPinger{}
	srv := api.NewServer(api.ServerDeps{DB: db})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)

	assertReady := func(want int) {
		t.Helper()
		res, err := http.Get(ts.URL + "/readyz")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("status %d body %q", res.StatusCode, body)
		}
		if strings.Contains(string(body), "hunter2") {
			t.Fatalf("leaked %q", body)
		}
	}
	assertReady(http.StatusOK)
	db.fail = true
	assertReady(http.StatusServiceUnavailable)
	db.fail = false
	assertReady(http.StatusOK)
}

func TestVersionedErrorsAndCORS(t *testing.T) {
	srv := api.NewServer(api.ServerDeps{WebOrigin: "http://127.0.0.1:5199", BodyLimit: 32})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)

	statusRes, err := http.Get(ts.URL + "/api/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	defer statusRes.Body.Close()
	var statusBody struct {
		Service     string `json:"service"`
		PresentedAt string `json:"presentedAt"`
	}
	if err := json.NewDecoder(statusRes.Body).Decode(&statusBody); err != nil {
		t.Fatal(err)
	}
	if statusRes.StatusCode != http.StatusOK || statusBody.Service != "varyaa" || !strings.Contains(statusBody.PresentedAt, "+05:30") {
		t.Fatalf("status %#v %d", statusBody, statusRes.StatusCode)
	}

	missing, err := http.Get(ts.URL + "/api/v1/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	missingText := mustText(t, missing)
	if missing.StatusCode != http.StatusNotFound || strings.Contains(missingText, "pq:") || strings.Contains(missingText, "goroutine") {
		t.Fatalf("missing %d %s", missing.StatusCode, missingText)
	}

	bad, err := http.Post(ts.URL+"/api/v1/companies", "application/json", strings.NewReader("{"))
	if err != nil {
		t.Fatal(err)
	}
	defer bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad json %d", bad.StatusCode)
	}
	unauth, err := http.Post(ts.URL+"/api/v1/companies", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth %d", unauth.StatusCode)
	}
	large, err := http.Post(ts.URL+"/api/v1/companies", "application/json", strings.NewReader(`{"legalName":"abcdefghijklmnopqrstuvwxyz"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer large.Body.Close()
	if large.StatusCode != http.StatusBadRequest {
		t.Fatalf("large %d %s", large.StatusCode, mustText(t, large))
	}

	req, _ := http.NewRequest(http.MethodOptions, ts.URL+"/api/v1/status", nil)
	req.Header.Set("Origin", "http://127.0.0.1:5199")
	allowed, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	allowed.Body.Close()
	if allowed.Header.Get("Access-Control-Allow-Origin") != "http://127.0.0.1:5199" {
		t.Fatal("expected exact origin")
	}
	other, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/status", nil)
	other.Header.Set("Origin", "https://evil.example")
	denied, err := http.DefaultClient.Do(other)
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("reflected unexpected origin")
	}

	echo, _ := http.NewRequest(http.MethodGet, ts.URL+"/livez", nil)
	echo.Header.Set("X-Request-ID", "req_123")
	echoRes, err := http.DefaultClient.Do(echo)
	if err != nil {
		t.Fatal(err)
	}
	echoRes.Body.Close()
	if echoRes.Header.Get("X-Request-ID") != "req_123" {
		t.Fatalf("request id %s", echoRes.Header.Get("X-Request-ID"))
	}

}

func TestTrustedBrowserOriginsCORS(t *testing.T) {
	origins := api.NewBrowserOrigins([]string{"https://varyaa.com", "https://www.varyaa.com"})
	srv := api.NewServer(api.ServerDeps{WebOrigin: "https://varyaa.com", BrowserOrigins: origins})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/status", nil)
	req.Header.Set("Origin", "https://www.varyaa.com")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("Access-Control-Allow-Origin") != "https://www.varyaa.com" {
		t.Fatalf("secondary trusted origin not allowed: %s", res.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestWriteErrorHidesInternalDetails(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/companies", nil)
	req.Header.Set("X-Request-ID", "req_err")
	srv := api.NewServer(api.ServerDeps{})
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, req)
	// The request id middleware wraps the handler used above. Call WriteError directly too.
	direct := httptest.NewRecorder()
	api.WriteError(direct, req, &platform.ValidationError{Fields: map[string]string{"legalName": "required"}})
	if direct.Code != http.StatusUnprocessableEntity || strings.Contains(direct.Body.String(), "pq:") {
		t.Fatalf("validation %d %s", direct.Code, direct.Body.String())
	}
	conflict := httptest.NewRecorder()
	api.WriteError(conflict, req, platform.ErrConflict)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("conflict %d", conflict.Code)
	}
	internal := httptest.NewRecorder()
	api.WriteError(internal, req, errors.New("password=hunter2 postgres://varyaa:varyaa_local@localhost/varyaa"))
	if internal.Code != http.StatusInternalServerError || strings.Contains(internal.Body.String(), "hunter2") || strings.Contains(internal.Body.String(), "varyaa_local") {
		t.Fatalf("internal leaked %s", internal.Body.String())
	}
}

func TestRateLimitDoesNotBlockProbes(t *testing.T) {
	srv := api.NewServer(api.ServerDeps{Limiter: api.NewLimiter(1, time.Minute)})
	first := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	first.RemoteAddr = "203.0.113.8:1000"
	firstRec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(firstRec, first)
	second := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	second.RemoteAddr = "203.0.113.8:1000"
	secondRec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(secondRec, second)
	if firstRec.Code != http.StatusOK || secondRec.Code != http.StatusTooManyRequests {
		t.Fatalf("codes %d %d", firstRec.Code, secondRec.Code)
	}
	probe := httptest.NewRequest(http.MethodGet, "/livez", nil)
	probe.RemoteAddr = "203.0.113.8:1000"
	probeRec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(probeRec, probe)
	if probeRec.Code != http.StatusOK {
		t.Fatalf("probe %d", probeRec.Code)
	}
}

func TestGracefulShutdown(t *testing.T) {
	srv := api.NewServer(api.ServerDeps{Addr: "127.0.0.1:0"})
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		t.Fatal(err)
	}
	srv.Addr = ln.Addr().String()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()

	baseURL := "http://" + srv.Addr
	res, err := http.Get(baseURL + "/livez")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := api.ShutdownGracefully(ctx, srv); err != nil {
		t.Fatal(err)
	}
	if serveErr := <-errCh; serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		t.Fatalf("serve: %v", serveErr)
	}
	if _, err := http.Get(baseURL + "/livez"); err == nil {
		t.Fatal("expected request after shutdown to fail")
	}
}

func mustText(t *testing.T, res *http.Response) string {
	t.Helper()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}
