package api

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"

	"varyaa/api/internal/auth"
)

const (
	sessionCookieName = "varyaa_session"
	csrfCookieName    = "varyaa_csrf"
)

// localClientToken partitions loopback rate limits for one local test run.
// Production ignores the header. A public client cannot change its TCP address.
var localClientToken = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

type authHTTP struct {
	svc     *auth.Service
	origins BrowserOrigins
	secure  bool
}

func registerAuth(mux *http.ServeMux, svc *auth.Service, origins BrowserOrigins, secure bool) {
	h := &authHTTP{svc: svc, origins: origins, secure: secure}
	mux.HandleFunc("POST /api/v1/auth/register", h.register)
	mux.HandleFunc("POST /api/v1/auth/register/verify", h.registerVerify)
	mux.HandleFunc("POST /api/v1/auth/company/otp", h.companyOTP)
	mux.HandleFunc("POST /api/v1/auth/company/verify", h.companyVerify)
	mux.HandleFunc("POST /api/v1/auth/recipient/otp", h.recipientOTP)
	mux.HandleFunc("POST /api/v1/auth/recipient/verify", h.recipientVerify)
	mux.HandleFunc("POST /api/v1/auth/logout", h.logout)
	mux.HandleFunc("POST /api/v1/auth/logout-all", h.logoutAll)
	mux.HandleFunc("GET /api/v1/auth/session", h.session)
	mux.HandleFunc("POST /api/v1/auth/sensitive/otp", h.sensitiveOTP)
	mux.HandleFunc("POST /api/v1/auth/sensitive/verify", h.sensitiveVerify)
	mux.HandleFunc("POST /api/v1/me/sensitive-check", h.sensitiveCheck)
	mux.HandleFunc("GET /api/v1/me/companies", h.companies)
	mux.HandleFunc("GET /api/v1/me/companies/{id}", h.company)
	mux.HandleFunc("POST /api/v1/admin/login", h.adminLogin)
	mux.HandleFunc("POST /api/v1/admin/totp", h.adminTOTP)
	mux.HandleFunc("POST /api/v1/admin/recovery", h.adminRecovery)
	mux.HandleFunc("POST /api/v1/admin/recovery/confirm", h.adminRecoveryConfirm)
}

func (h *authHTTP) register(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		LegalName   string `json:"legalName"`
		DisplayName string `json:"displayName"`
		HRName      string `json:"hrName"`
		WorkEmail   string `json:"workEmail"`
		Phone       string `json:"phone"`
		Website     string `json:"website"`
		Designation string `json:"designation"`
		CompanySize string `json:"companySize"`
		Consent     bool   `json:"consent"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	pending, err := h.svc.BeginRegistration(r.Context(), auth.Registration{
		LegalName: body.LegalName, DisplayName: body.DisplayName, HRName: body.HRName,
		WorkEmail: body.WorkEmail, Phone: body.Phone, Website: body.Website,
		Designation: body.Designation, CompanySize: body.CompanySize, Consent: body.Consent,
	}, clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writePending(w, pending)
}

func (h *authHTTP) registerVerify(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		WorkEmail string `json:"workEmail"`
		Code      string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.svc.CompleteRegistration(r.Context(), body.WorkEmail, body.Code, clientIP(r), RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.setSession(w, result)
	writeJSON(w, http.StatusCreated, sessionBody(result))
}

func (h *authHTTP) companyOTP(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		WorkEmail string `json:"workEmail"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	pending, err := h.svc.BeginCompanyOTP(r.Context(), body.WorkEmail, clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writePending(w, pending)
}

func (h *authHTTP) companyVerify(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		WorkEmail    string `json:"workEmail"`
		Code         string `json:"code"`
		KeepSignedIn *bool  `json:"keepSignedIn"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.svc.CompleteCompanyOTP(r.Context(), body.WorkEmail, body.Code, clientIP(r), RequestID(r.Context()), readCookie(r, sessionCookieName), body.KeepSignedIn)
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.setSession(w, result)
	writeJSON(w, http.StatusOK, sessionBody(result))
}

func (h *authHTTP) recipientOTP(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		WorkEmail string `json:"workEmail"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	pending, err := h.svc.BeginRecipientOTP(r.Context(), body.WorkEmail, clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writePending(w, pending)
}

func (h *authHTTP) recipientVerify(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		WorkEmail string `json:"workEmail"`
		Code      string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	outcome, err := h.svc.CompleteRecipientOTP(r.Context(), body.WorkEmail, body.Code, readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	if outcome.NoCampaign {
		writeJSON(w, http.StatusOK, map[string]string{"status": "no_campaign", "message": auth.NoCampaignMessage})
		return
	}
	h.setSession(w, *outcome.Session)
	writeJSON(w, http.StatusOK, sessionBody(*outcome.Session))
}

func (h *authHTTP) logout(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	if err := h.svc.Logout(r.Context(), readCookie(r, sessionCookieName), RequestID(r.Context())); err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHTTP) logoutAll(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	if err := h.svc.LogoutAll(r.Context(), readCookie(r, sessionCookieName), RequestID(r.Context())); err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHTTP) session(w http.ResponseWriter, r *http.Request) {
	result, err := h.svc.Restore(r.Context(), readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.setSession(w, result)
	writeJSON(w, http.StatusOK, sessionBody(result))
}

func (h *authHTTP) sensitiveOTP(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	pending, err := h.svc.BeginSensitiveOTP(r.Context(), readCookie(r, sessionCookieName), clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writePending(w, pending)
}

func (h *authHTTP) sensitiveVerify(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	until, err := h.svc.CompleteSensitiveOTP(r.Context(), readCookie(r, sessionCookieName), body.Code)
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "verified", "freshUntil": until.Format(time.RFC3339Nano)})
}

func (h *authHTTP) sensitiveCheck(w http.ResponseWriter, r *http.Request) {
	if !h.requireCSRF(w, r) {
		return
	}
	if err := h.svc.RequireFresh(r.Context(), readCookie(r, sessionCookieName)); err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *authHTTP) companies(w http.ResponseWriter, r *http.Request) {
	companies, err := h.svc.CompaniesForSession(r.Context(), readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": companies})
}

func (h *authHTTP) company(w http.ResponseWriter, r *http.Request) {
	company, err := h.svc.CompanyForSession(r.Context(), readCookie(r, sessionCookieName), r.PathValue("id"))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, company)
}

func (h *authHTTP) adminLogin(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	challengeID, err := h.svc.BeginAdminLogin(r.Context(), body.Email, body.Password, clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "totp_required", "challengeId": challengeID})
}

func (h *authHTTP) adminTOTP(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		ChallengeID string `json:"challengeId"`
		Code        string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.svc.CompleteAdminTOTP(r.Context(), body.ChallengeID, body.Code, RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.setSession(w, result)
	writeJSON(w, http.StatusOK, sessionBody(result))
}

func (h *authHTTP) adminRecovery(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		Recovery string `json:"recoveryCode"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	challengeID, otpauthURL, err := h.svc.BeginRecovery(r.Context(), body.Email, body.Password, body.Recovery, clientIP(r))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reenroll", "challengeId": challengeID, "otpauthUrl": otpauthURL})
}

func (h *authHTTP) adminRecoveryConfirm(w http.ResponseWriter, r *http.Request) {
	if !h.allowOrigin(w, r) {
		return
	}
	var body struct {
		ChallengeID string `json:"challengeId"`
		Code        string `json:"code"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	result, err := h.svc.ConfirmRecovery(r.Context(), body.ChallengeID, body.Code, RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		h.writeAuthErr(w, r, err)
		return
	}
	h.setSession(w, result)
	writeJSON(w, http.StatusOK, sessionBody(result))
}

func (h *authHTTP) requireCSRF(w http.ResponseWriter, r *http.Request) bool {
	if !h.allowOrigin(w, r) {
		return false
	}
	if err := h.svc.CheckCSRF(r.Context(), readCookie(r, sessionCookieName), r.Header.Get("X-CSRF-Token")); err != nil {
		h.writeAuthErr(w, r, err)
		return false
	}
	return true
}

func (h *authHTTP) allowOrigin(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return false
	}
	return true
}

func (h *authHTTP) setSession(w http.ResponseWriter, result auth.SessionResult) {
	sameSite := http.SameSiteLaxMode
	if result.Audience == "admin" {
		sameSite = http.SameSiteStrictMode
	}
	session := &http.Cookie{
		Name: sessionCookieName, Value: result.RawToken, Path: "/", HttpOnly: true,
		Secure: h.secure, SameSite: sameSite,
	}
	csrf := &http.Cookie{
		Name: csrfCookieName, Value: result.CSRFToken, Path: "/",
		Secure: h.secure, SameSite: sameSite,
	}
	if result.KeepSignedIn && !result.ExpiresAt.IsZero() {
		session.Expires = result.ExpiresAt
		session.MaxAge = int(time.Until(result.ExpiresAt).Seconds())
		csrf.Expires = result.ExpiresAt
		csrf.MaxAge = session.MaxAge
	}
	if result.RawToken != "" {
		http.SetCookie(w, session)
	}
	if result.CSRFToken != "" {
		http.SetCookie(w, csrf)
	}
}

func (h *authHTTP) clearSession(w http.ResponseWriter) {
	for _, name := range []string{sessionCookieName, csrfCookieName} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, Secure: h.secure, HttpOnly: name == sessionCookieName})
	}
}

func (h *authHTTP) writeAuthErr(w http.ResponseWriter, r *http.Request, err error) {
	var failure *auth.Failure
	if errors.As(err, &failure) {
		status := http.StatusUnauthorized
		switch failure.Code {
		case "rate_limited", "resend_wait":
			status = http.StatusTooManyRequests
		case "fresh_otp_required", "csrf":
			status = http.StatusForbidden
		}
		body := map[string]any{"code": failure.Code, "message": failure.Message, "requestId": RequestID(r.Context())}
		if !failure.RetryAt.IsZero() {
			body["retryAt"] = failure.RetryAt.Format(time.RFC3339Nano)
		}
		writeJSON(w, status, map[string]any{"error": body})
		return
	}
	WriteError(w, r, err)
}

func sessionBody(result auth.SessionResult) map[string]any {
	companies := result.Companies
	if companies == nil {
		companies = []auth.CompanyView{}
	}
	body := map[string]any{
		"status":        "authenticated",
		"audience":      result.Audience,
		"csrfToken":     result.CSRFToken,
		"expiresAt":     result.ExpiresAt.Format(time.RFC3339Nano),
		"selectionOpen": result.SelectionOpen,
		"keepSignedIn":  result.KeepSignedIn,
		"user":          result.User,
		"companies":     companies,
	}
	if result.CampaignRef != "" {
		body["campaignRef"] = result.CampaignRef
	}
	return body
}

func writePending(w http.ResponseWriter, pending auth.Pending) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":            "pending",
		"message":           pending.Message,
		"resendAvailableAt": pending.ResendAvailableAt.Format(time.RFC3339Nano),
	})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dest any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return false
	}
	return true
}

func readCookie(r *http.Request, name string) string {
	cookie, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func clientIP(r *http.Request) string {
	host := remoteHost(r)
	if os.Getenv("APP_ENV") != "production" && loopbackHost(host) {
		token := r.Header.Get("X-Varyaa-Local-Client")
		if localClientToken.MatchString(token) {
			return host + "#" + token
		}
	}
	return host
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || host == "" {
		if r.RemoteAddr == "" {
			return "unknown"
		}
		return r.RemoteAddr
	}
	return host
}

func loopbackHost(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
