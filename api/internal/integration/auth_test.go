//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"varyaa/api"
	"varyaa/api/internal/auth"
	"varyaa/api/internal/mail"
	"varyaa/api/internal/payment"
	"varyaa/api/internal/platform"
)

var clockSeq atomic.Int64

type frozenClock struct {
	mu sync.Mutex
	at time.Time
}

func newClock() *frozenClock {
	day := clockSeq.Add(1)
	return &frozenClock{at: time.Date(2031, 1, 1, 8, 0, 0, 0, time.UTC).Add(time.Duration(day) * 48 * time.Hour)}
}

func (f *frozenClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.at
}

func (f *frozenClock) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at = f.at.Add(d)
}

type authEnv struct {
	server *httptest.Server
	mail   *mail.Memory
	clock  *frozenClock
	logs   *bytes.Buffer
	pay    *payment.Service
	sim    *payment.Simulator
}

func startAuth(t *testing.T, gate auth.RecipientGate) authEnv {
	t.Helper()
	clock := newClock()
	box := mail.NewMemory()
	logs := &bytes.Buffer{}
	svc, err := auth.NewService(testPool, auth.Options{
		Pepper:        strings.Repeat("p", 32),
		SessionSecret: strings.Repeat("s", 32),
		TOTPKey:       bytes.Repeat([]byte{9}, 32),
		Sender:        box,
		Gate:          gate,
		Clock:         clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(api.ServerDeps{
		WebOrigin: "http://127.0.0.1:5199",
		DB:        testPool,
		Auth:      svc,
		Logger:    slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{ReplaceAttr: platform.ReplaceAttr})),
	})
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(ts.Close)
	return authEnv{server: ts, mail: box, clock: clock, logs: logs}
}

type apiClient struct {
	t       *testing.T
	base    string
	cookies map[string]string
	csrf    string
}

func (e authEnv) client(t *testing.T) *apiClient {
	return &apiClient{t: t, base: e.server.URL, cookies: map[string]string{}}
}

func (c *apiClient) do(method, path, body string, csrf bool) (int, map[string]any, string) {
	c.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if csrf {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for name, value := range c.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	for _, cookie := range res.Cookies() {
		if cookie.MaxAge < 0 {
			delete(c.cookies, cookie.Name)
			continue
		}
		c.cookies[cookie.Name] = cookie.Value
	}
	raw, _ := io.ReadAll(res.Body)
	var payload map[string]any
	_ = json.Unmarshal(raw, &payload)
	if token, ok := payload["csrfToken"].(string); ok && token != "" {
		c.csrf = token
	}
	return res.StatusCode, payload, string(raw)
}

func (e authEnv) code(t *testing.T) string {
	t.Helper()
	match := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(e.mail.LastText())
	if len(match) != 2 {
		t.Fatal("email did not contain a code")
	}
	return match[1]
}

func registerBody(email string, consent bool) string {
	payload, _ := json.Marshal(map[string]any{
		"legalName": "Northwind Labs", "hrName": "Asha Menon", "workEmail": email,
		"phone": "+91 90000 00001", "website": "https://northwind.example",
		"designation": "HR Manager", "companySize": "10-249", "consent": consent,
	})
	return string(payload)
}

func errorCode(payload map[string]any) string {
	errBody, _ := payload["error"].(map[string]any)
	code, _ := errBody["code"].(string)
	return code
}

func TestRegistrationAndOTPControls(t *testing.T) {
	env := startAuth(t, nil)
	client := env.client(t)
	email := "owner-" + strings.ToLower(t.Name()) + "@example.com"

	status, payload, _ := client.do(http.MethodPost, "/api/v1/auth/register", registerBody(email, false), false)
	if status != http.StatusUnprocessableEntity || errorCode(payload) != "validation_failed" {
		t.Fatalf("consent %d %#v", status, payload)
	}
	status, _, raw := client.do(http.MethodPost, "/api/v1/auth/register", `{"legalName":"A","hrName":"B","workEmail":"a@b.co","phone":"9000000000","consent":true,"gstin":"09ABCDE1234F1Z5"}`, false)
	if status != http.StatusBadRequest || strings.Contains(raw, "gstin") && strings.Contains(strings.ToLower(raw), "09abcde") {
		t.Fatalf("gstin %d %s", status, raw)
	}

	status, payload, raw = client.do(http.MethodPost, "/api/v1/auth/register", registerBody(email, true), false)
	if status != http.StatusOK || payload["status"] != "pending" || strings.Contains(raw, env.code(t)) {
		t.Fatalf("start %d %s", status, raw)
	}
	code := env.code(t)
	stored, err := auth.NewService(testPool, auth.Options{Pepper: strings.Repeat("p", 32), SessionSecret: strings.Repeat("s", 32), TOTPKey: bytes.Repeat([]byte{9}, 32), Sender: mail.NewMemory(), Clock: env.clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	found, err := stored.SecretStored(context.Background(), code)
	if err != nil || found {
		t.Fatalf("plaintext stored %v %v", found, err)
	}
	if strings.Contains(env.logs.String(), code) {
		t.Fatal("otp written to logs")
	}

	env.clock.Advance(59 * time.Second)
	status, payload, _ = client.do(http.MethodPost, "/api/v1/auth/register", registerBody(email, true), false)
	if status != http.StatusTooManyRequests || errorCode(payload) != "resend_wait" {
		t.Fatalf("early resend %d %#v", status, payload)
	}
	env.clock.Advance(time.Second)
	before := env.mail.Count()
	status, _, _ = client.do(http.MethodPost, "/api/v1/auth/register", registerBody(email, true), false)
	if status != http.StatusOK || env.mail.Count() != before+1 {
		t.Fatalf("resend after 60s %d count %d", status, env.mail.Count())
	}
	latest := env.code(t)
	status, payload, _ = client.do(http.MethodPost, "/api/v1/auth/register/verify", `{"workEmail":"`+email+`","code":"`+code+`"}`, false)
	if status != http.StatusUnauthorized || errorCode(payload) != "otp_invalid" {
		t.Fatalf("superseded %d %#v", status, payload)
	}

	var first, second int
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		first, _, _ = client.do(http.MethodPost, "/api/v1/auth/register/verify", `{"workEmail":"`+email+`","code":"`+latest+`"}`, false)
	}()
	other := env.client(t)
	go func() {
		defer wg.Done()
		second, _, _ = other.do(http.MethodPost, "/api/v1/auth/register/verify", `{"workEmail":"`+email+`","code":"`+latest+`"}`, false)
	}()
	wg.Wait()
	if (first == http.StatusCreated) == (second == http.StatusCreated) {
		t.Fatalf("concurrent verify %d %d", first, second)
	}
	winner := client
	if second == http.StatusCreated {
		winner = other
	}
	status, payload, _ = winner.do(http.MethodGet, "/api/v1/auth/session", "", false)
	if status != http.StatusOK || payload["audience"] != "company" {
		t.Fatalf("session %d %#v", status, payload)
	}
	companies, _ := payload["companies"].([]any)
	if len(companies) != 1 {
		t.Fatalf("companies %#v", payload["companies"])
	}
	company, _ := companies[0].(map[string]any)
	if company["legalName"] != "Northwind Labs" || company["displayName"] != "Northwind Labs" || company["role"] != "owner" {
		t.Fatalf("company %#v", company)
	}
	status, _, _ = winner.do(http.MethodPost, "/api/v1/auth/register/verify", `{"workEmail":"`+email+`","code":"`+latest+`"}`, false)
	if status != http.StatusUnauthorized {
		t.Fatalf("reused %d", status)
	}

	env.clock.Advance(61 * time.Second)
	mails := env.mail.Count()
	status, payload, _ = client.do(http.MethodPost, "/api/v1/auth/register", registerBody(email, true), false)
	if status != http.StatusOK || payload["message"] != "If this address can continue, a code is on its way." || env.mail.Count() != mails {
		t.Fatalf("duplicate register %d %#v mails %d", status, payload, env.mail.Count())
	}
}

func TestCompanySessionLifecycle(t *testing.T) {
	env := startAuth(t, nil)
	emailA := "a-" + strings.ToLower(t.Name()) + "@example.com"
	emailB := "b-" + strings.ToLower(t.Name()) + "@example.com"
	clientA := registerCompany(t, env, emailA, "Alpha Co")
	clientB := registerCompany(t, env, emailB, "Beta Co")
	_, listed, _ := clientB.do(http.MethodGet, "/api/v1/me/companies", "", false)
	rows, _ := listed["companies"].([]any)
	if len(rows) != 1 {
		t.Fatalf("beta companies %#v", listed)
	}
	betaID, _ := rows[0].(map[string]any)["id"].(string)
	if status, _, _ := clientA.do(http.MethodGet, "/api/v1/me/companies/"+betaID, "", false); status != http.StatusNotFound {
		t.Fatalf("cross company %d", status)
	}
	if status, _, _ := clientB.do(http.MethodGet, "/api/v1/me/companies/"+betaID, "", false); status != http.StatusOK {
		t.Fatal("own company was hidden")
	}
	if status, _, _ := clientA.do(http.MethodPost, "/api/v1/me/sensitive-check", "", true); status != http.StatusForbidden {
		t.Fatalf("fresh required %d", status)
	}
	env.clock.Advance(61 * time.Second)
	if status, _, _ := clientA.do(http.MethodPost, "/api/v1/auth/sensitive/otp", "", true); status != http.StatusOK {
		t.Fatal("sensitive otp")
	}
	if status, _, _ := clientA.do(http.MethodPost, "/api/v1/auth/sensitive/verify", `{"code":"`+env.code(t)+`"}`, true); status != http.StatusOK {
		t.Fatal("sensitive verify")
	}
	if status, _, _ := clientA.do(http.MethodPost, "/api/v1/me/sensitive-check", "", true); status != http.StatusNoContent {
		t.Fatal("fresh check")
	}

	unknown := env.client(t)
	status, knownBody, _ := clientA.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false)
	env.clock.Advance(61 * time.Second)
	unknownStatus, unknownBody, unknownRaw := unknown.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"missing-`+emailA+`"}`, false)
	if status != http.StatusOK || unknownStatus != http.StatusOK || knownBody["message"] != unknownBody["message"] || strings.Contains(unknownRaw, "missing") {
		t.Fatalf("generic %d %d %#v %#v", status, unknownStatus, knownBody, unknownBody)
	}
	if env.mail.LastText() == "" || strings.Contains(env.mail.LastText(), "Alpha") {
		t.Fatal("company mail leaked context or was missing")
	}

	fresh := env.client(t)
	env.clock.Advance(61 * time.Second)
	if status, _, _ := fresh.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false); status != http.StatusOK {
		t.Fatalf("login otp %d", status)
	}
	code := env.code(t)
	env.clock.Advance(10*time.Minute - time.Millisecond)
	early := env.client(t)
	if status, _, _ := early.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+emailA+`","code":"`+code+`"}`, false); status != http.StatusOK {
		t.Fatalf("valid before expiry %d", status)
	}
	env.clock.Advance(61 * time.Second)
	if status, _, _ := fresh.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false); status != http.StatusOK {
		t.Fatal("otp for expiry")
	}
	expiredCode := env.code(t)
	env.clock.Advance(10 * time.Minute)
	status, payload, _ := fresh.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+emailA+`","code":"`+expiredCode+`"}`, false)
	if status != http.StatusUnauthorized || errorCode(payload) != "otp_expired" {
		t.Fatalf("expired %d %#v", status, payload)
	}

	env.clock.Advance(61 * time.Second)
	if status, _, _ := fresh.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false); status != http.StatusOK {
		t.Fatal("otp for attempts")
	}
	good := env.code(t)
	var last string
	for i := 0; i < 5; i++ {
		status, payload, _ = fresh.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+emailA+`","code":"000000"}`, false)
		last = errorCode(payload)
	}
	if last != "otp_locked" {
		t.Fatalf("attempts ended %s", last)
	}
	status, payload, _ = fresh.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+emailA+`","code":"`+good+`"}`, false)
	if errorCode(payload) != "otp_locked" {
		t.Fatalf("locked correct code %#v", payload)
	}

	env.clock.Advance(16 * time.Minute)
	for i := 0; i < 5; i++ {
		env.clock.Advance(61 * time.Second)
		status, payload, _ = fresh.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false)
		if status != http.StatusOK {
			t.Fatalf("send %d %d %#v", i, status, payload)
		}
	}
	env.clock.Advance(61 * time.Second)
	status, payload, _ = fresh.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false)
	if status != http.StatusTooManyRequests || errorCode(payload) != "rate_limited" {
		t.Fatalf("email throttle %d %#v", status, payload)
	}

	env.clock.Advance(16 * time.Minute)
	for i := 0; i < 20; i++ {
		probe := env.client(t)
		status, _, _ = probe.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"ip-`+strings.ReplaceAll(t.Name(), "/", "-")+`-`+string(rune('a'+i))+`@example.com"}`, false)
		if status != http.StatusOK {
			t.Fatalf("ip send %d %d", i, status)
		}
	}
	status, payload, _ = env.client(t).do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"ip-overflow-`+emailA+`"}`, false)
	if status != http.StatusTooManyRequests || errorCode(payload) != "rate_limited" {
		t.Fatalf("ip throttle %d %#v", status, payload)
	}

	env.clock.Advance(16 * time.Minute)
	first := env.client(t)
	second := env.client(t)
	login(t, env, first, emailA)
	login(t, env, second, emailA)
	if status, _, _ := first.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusOK {
		t.Fatal("first device dropped")
	}
	status, payload, _ = first.do(http.MethodPost, "/api/v1/auth/logout-all", "", false)
	if status != http.StatusForbidden || errorCode(payload) != "csrf" {
		t.Fatalf("csrf %d %#v", status, payload)
	}
	status, _, _ = first.do(http.MethodPost, "/api/v1/auth/logout-all", "", true)
	if status != http.StatusNoContent {
		t.Fatalf("logout all %d", status)
	}
	if status, _, _ := first.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("first still signed in")
	}
	if status, _, _ := second.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("second still signed in")
	}

	rotated := env.client(t)
	login(t, env, rotated, emailA)
	old := rotated.cookies["varyaa_session"]
	env.clock.Advance(61 * time.Second)
	login(t, env, rotated, emailA)
	if rotated.cookies["varyaa_session"] == old {
		t.Fatal("session was not rotated")
	}
	stale := env.client(t)
	stale.cookies["varyaa_session"] = old
	if status, _, _ := stale.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("rotated session still valid")
	}

	env.clock.Advance(13 * 24 * time.Hour)
	if status, _, _ := rotated.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusOK {
		t.Fatal("sliding session ended early")
	}
	env.clock.Advance(14*24*time.Hour + time.Second)
	if status, _, _ := rotated.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("idle session remained")
	}

	short := env.client(t)
	env.clock.Advance(16 * time.Minute)
	if status, _, _ := short.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+emailA+`"}`, false); status != http.StatusOK {
		t.Fatal("short otp")
	}
	status, _, _ = short.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+emailA+`","code":"`+env.code(t)+`","keepSignedIn":false}`, false)
	if status != http.StatusOK {
		t.Fatalf("short session %d", status)
	}
	env.clock.Advance(12*time.Hour + time.Second)
	if status, _, _ := short.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("short session remained")
	}

}

func TestRecipientAndAdmin(t *testing.T) {
	env := startAuth(t, nil)
	email := "recipient-" + strings.ToLower(t.Name()) + "@example.com"
	client := env.client(t)
	if status, _, raw := client.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+email+`"}`, false); status != http.StatusOK || strings.Contains(raw, "campaign") {
		t.Fatalf("recipient otp %d %s", status, raw)
	}
	status, payload, raw := client.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false)
	if status != http.StatusOK || payload["message"] != auth.NoCampaignMessage || strings.Contains(raw, "company") || client.cookies["varyaa_session"] != "" {
		t.Fatalf("no campaign %d %s", status, raw)
	}

	gate := &fixtureGate{}
	envOpen := startAuth(t, gate)
	gate.access = auth.RecipientAccess{Eligible: true, CampaignRef: "camp-test", Deadline: envOpen.clock.Now().Add(48 * time.Hour), SelectionOpen: true}
	openClient := envOpen.client(t)
	openEmail := "open-" + email
	if status, _, _ := openClient.do(http.MethodPost, "/api/v1/auth/recipient/otp", `{"workEmail":"`+openEmail+`"}`, false); status != http.StatusOK {
		t.Fatal("eligible otp")
	}
	status, payload, raw = openClient.do(http.MethodPost, "/api/v1/auth/recipient/verify", `{"workEmail":"`+openEmail+`","code":"`+envOpen.code(t)+`"}`, false)
	if status != http.StatusOK || payload["campaignRef"] != "camp-test" || payload["selectionOpen"] != true || strings.Contains(envOpen.mail.LastText(), "camp-test") {
		t.Fatalf("eligible %d %s mail %s", status, raw, envOpen.mail.LastText())
	}

	adminEmail := "admin-" + strings.ToLower(t.Name()) + "@example.com"
	password := "local-admin-pass-1"
	svc := serviceFor(t, env)
	otpauthURL, codes, err := svc.BootstrapAdmin(context.Background(), adminEmail, password, "Varyaa Admin")
	if err != nil || len(codes) != 8 || otpauthURL == "" {
		t.Fatal("bootstrap failed")
	}
	secret := secretFrom(t, otpauthURL)
	admin := env.client(t)
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/login", `{"email":"`+adminEmail+`","password":"wrong-password-1"}`, false)
	if status != http.StatusUnauthorized || errorCode(payload) != "admin_rejected" {
		t.Fatalf("bad password %d %#v", status, payload)
	}
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/login", `{"email":"`+adminEmail+`","password":"`+password+`"}`, false)
	if status != http.StatusOK || payload["status"] != "totp_required" {
		t.Fatalf("admin password %d %#v", status, payload)
	}
	challengeID, _ := payload["challengeId"].(string)
	good, err := totp.GenerateCode(secret, env.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/totp", `{"challengeId":"`+challengeID+`","code":"000000"}`, false)
	if errorCode(payload) != "totp_invalid" {
		t.Fatalf("bad totp %#v", payload)
	}
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/login", `{"email":"`+adminEmail+`","password":"`+password+`"}`, false)
	challengeID, _ = payload["challengeId"].(string)
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/totp", `{"challengeId":"`+challengeID+`","code":"`+good+`"}`, false)
	if status != http.StatusOK || payload["audience"] != "admin" {
		t.Fatalf("admin session %d %#v", status, payload)
	}
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/login", `{"email":"`+adminEmail+`","password":"`+password+`"}`, false)
	challengeID, _ = payload["challengeId"].(string)
	status, payload, _ = admin.do(http.MethodPost, "/api/v1/admin/totp", `{"challengeId":"`+challengeID+`","code":"`+good+`"}`, false)
	if errorCode(payload) != "totp_replay" {
		t.Fatalf("replay %#v", payload)
	}
	env.clock.Advance(24*time.Hour + time.Second)
	if status, _, _ := admin.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("admin session outlived 24h")
	}

	env.clock.Advance(-24 * time.Hour)
	recovery := env.client(t)
	status, payload, raw = recovery.do(http.MethodPost, "/api/v1/admin/recovery", `{"email":"`+adminEmail+`","password":"`+password+`","recoveryCode":"`+codes[0]+`"}`, false)
	if status != http.StatusOK || payload["status"] != "reenroll" || strings.Contains(env.logs.String(), codes[0]) {
		t.Fatalf("recovery %d %s", status, raw)
	}
	nextSecret := secretFrom(t, payload["otpauthUrl"].(string))
	nextCode, err := totp.GenerateCode(nextSecret, env.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, payload, _ = recovery.do(http.MethodPost, "/api/v1/admin/recovery/confirm", `{"challengeId":"`+payload["challengeId"].(string)+`","code":"`+nextCode+`"}`, false)
	if status != http.StatusOK || payload["audience"] != "admin" {
		t.Fatalf("recovery confirm %d %#v", status, payload)
	}
}

type fixtureGate struct {
	access auth.RecipientAccess
}

func (g *fixtureGate) Lookup(context.Context, string) (auth.RecipientAccess, error) {
	return g.access, nil
}

func TestSessionReadKeepsCSRF(t *testing.T) {
	env := startAuth(t, nil)
	email := "stable-csrf-" + strings.ReplaceAll(t.Name(), "/", "-") + "@example.com"
	client := registerCompany(t, env, email, "Stable CSRF")
	original := client.csrf
	peers := []*apiClient{client, cloneClient(client)}
	var wg sync.WaitGroup
	tokens := make([]string, len(peers))
	codes := make([]int, len(peers))
	wg.Add(len(peers))
	for i, peer := range peers {
		go func(i int, peer *apiClient) {
			defer wg.Done()
			status, body, _ := peer.do(http.MethodGet, "/api/v1/auth/session", "", false)
			codes[i] = status
			tokens[i], _ = body["csrfToken"].(string)
		}(i, peer)
	}
	wg.Wait()
	for i := range peers {
		if codes[i] != http.StatusOK || tokens[i] != original {
			t.Fatalf("parallel session %d status %d token changed", i, codes[i])
		}
	}
	status, body, _ := client.do(http.MethodGet, "/api/v1/auth/session", "", false)
	if status != http.StatusOK || body["csrfToken"] != original {
		t.Fatalf("later session read changed the CSRF token")
	}
	client.csrf = original
	if status, _, _ = client.do(http.MethodPost, "/api/v1/auth/logout", "", true); status != http.StatusNoContent {
		t.Fatalf("logout %d", status)
	}
	if status, _, _ = client.do(http.MethodGet, "/api/v1/auth/session", "", false); status != http.StatusUnauthorized {
		t.Fatal("revoked session was restored")
	}
}

func serviceFor(t *testing.T, env authEnv) *auth.Service {
	t.Helper()
	svc, err := auth.NewService(testPool, auth.Options{
		Pepper: strings.Repeat("p", 32), SessionSecret: strings.Repeat("s", 32),
		TOTPKey: bytes.Repeat([]byte{9}, 32), Sender: env.mail, Clock: env.clock.Now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func registerCompany(t *testing.T, env authEnv, email, legal string) *apiClient {
	t.Helper()
	client := env.client(t)
	body, _ := json.Marshal(map[string]any{
		"legalName": legal, "hrName": "HR " + legal, "workEmail": email, "phone": "9000000099", "consent": true,
	})
	env.clock.Advance(61 * time.Second)
	status, _, _ := client.do(http.MethodPost, "/api/v1/auth/register", string(body), false)
	if status != http.StatusOK {
		t.Fatalf("register %s %d", email, status)
	}
	status, _, _ = client.do(http.MethodPost, "/api/v1/auth/register/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false)
	if status != http.StatusCreated {
		t.Fatalf("verify %s %d", email, status)
	}
	return client
}

func login(t *testing.T, env authEnv, client *apiClient, email string) {
	t.Helper()
	env.clock.Advance(61 * time.Second)
	status, _, _ := client.do(http.MethodPost, "/api/v1/auth/company/otp", `{"workEmail":"`+email+`"}`, false)
	if status != http.StatusOK {
		t.Fatalf("login otp %d", status)
	}
	status, _, _ = client.do(http.MethodPost, "/api/v1/auth/company/verify", `{"workEmail":"`+email+`","code":"`+env.code(t)+`"}`, false)
	if status != http.StatusOK {
		t.Fatalf("login verify %d", status)
	}
}

func secretFrom(t *testing.T, otpauthURL string) string {
	t.Helper()
	index := strings.Index(otpauthURL, "secret=")
	if index < 0 {
		t.Fatal("enrolment url missing secret")
	}
	rest := otpauthURL[index+len("secret="):]
	if cut := strings.IndexAny(rest, "&"); cut >= 0 {
		rest = rest[:cut]
	}
	return rest
}
