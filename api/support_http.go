package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/support"
)

func registerSupport(mux *http.ServeMux, authn *auth.Service, svc *support.Service, origins BrowserOrigins) {
	h := &supportHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("POST /api/v1/public/support/login-help", h.publicCreate)
	mux.HandleFunc("GET /api/v1/companies/{id}/support/issues", h.companyList)
	mux.HandleFunc("POST /api/v1/companies/{id}/support/issues", h.companyCreate)
	mux.HandleFunc("GET /api/v1/companies/{id}/support/issues/{issueId}/attachments/{attachmentId}", h.companyAttachment)
	mux.HandleFunc("GET /api/v1/recipient/support/issues", h.recipientList)
	mux.HandleFunc("POST /api/v1/recipient/support/issues", h.recipientCreate)
	mux.HandleFunc("GET /api/v1/recipient/support/issues/{issueId}/attachments/{attachmentId}", h.recipientAttachment)
	mux.HandleFunc("GET /api/v1/admin/support/issues", h.adminList)
	mux.HandleFunc("GET /api/v1/admin/support/issues/{issueId}", h.adminGet)
	mux.HandleFunc("PATCH /api/v1/admin/support/issues/{issueId}", h.adminPatch)
	mux.HandleFunc("POST /api/v1/admin/support/issues/{issueId}/notes", h.adminNote)
	mux.HandleFunc("GET /api/v1/admin/support/issues/{issueId}/attachments/{attachmentId}", h.adminAttachment)
}

type supportHTTP struct {
	authn  *auth.Service
	svc    *support.Service
	origins BrowserOrigins
}

func (h *supportHTTP) publicCreate(w http.ResponseWriter, r *http.Request) {
	in, declared, bodies, err := parseSupportForm(r, true)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	photos, err := support.ValidateAttachments(declared, bodies)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	ip := support.ParseClientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For"))
	item, err := h.svc.CreatePublic(r.Context(), ip, RequestID(r.Context()), in, photos)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"issue": item})
}

func (h *supportHTTP) companyList(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	page, err := h.svc.CompanyIssues(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *supportHTTP) companyCreate(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	in, declared, bodies, err := parseSupportForm(r, false)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	photos, err := support.ValidateAttachments(declared, bodies)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	item, err := h.svc.CreateHR(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), in, photos)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"issue": item})
}

func (h *supportHTTP) companyAttachment(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, contentType, err := h.svc.OpenAttachment(r.Context(), "", r.PathValue("issueId"), r.PathValue("attachmentId"), "", principal.UserID, r.PathValue("id"))
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *supportHTTP) recipient(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeSupport(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeSupport(w, r, err)
		return auth.Principal{}, false
	}
	if principal.Audience != "recipient" {
		writeError(w, r, http.StatusForbidden, "forbidden", "This action is not available.", nil)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *supportHTTP) recipientList(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	page, err := h.svc.RecipientIssues(r.Context(), principal.Email)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *supportHTTP) recipientCreate(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, true)
	if !ok {
		return
	}
	in, declared, bodies, err := parseSupportForm(r, false)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	photos, err := support.ValidateAttachments(declared, bodies)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	item, err := h.svc.CreateRecipient(r.Context(), principal.UserID, principal.Email, RequestID(r.Context()), in, photos)
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"issue": item})
}

func (h *supportHTTP) recipientAttachment(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	body, contentType, err := h.svc.OpenAttachment(r.Context(), "", r.PathValue("issueId"), r.PathValue("attachmentId"), principal.Email, "", "")
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *supportHTTP) adminList(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok || !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	payload, err := h.svc.AdminList(r.Context(), principal.UserID, support.AdminListQuery{
		Q: q.Get("q"), Status: q.Get("status"), Category: q.Get("category"),
		CompanyID: q.Get("companyId"), Source: q.Get("source"), Page: page, PageSize: queryInt(r, "pageSize", 25),
	})
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *supportHTTP) adminGet(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok || !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	item, err := h.svc.AdminGet(r.Context(), principal.UserID, r.PathValue("issueId"))
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *supportHTTP) adminPatch(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok || !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	if err := h.svc.AdminSetStatus(r.Context(), principal.UserID, r.PathValue("issueId"), body.Status, RequestID(r.Context())); err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *supportHTTP) adminNote(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok || !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	note, err := h.svc.AdminAddNote(r.Context(), principal.UserID, r.PathValue("issueId"), body.Body, RequestID(r.Context()))
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, note)
}

func (h *supportHTTP) adminAttachment(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok || !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	body, contentType, err := h.svc.OpenAttachment(r.Context(), principal.UserID, r.PathValue("issueId"), r.PathValue("attachmentId"), "", "", "")
	if err != nil {
		writeSupport(w, r, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "inline")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *supportHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeSupport(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeSupport(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func parseSupportForm(r *http.Request, public bool) (support.CreateInput, []string, [][]byte, error) {
	in := support.CreateInput{}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		raw, err := io.ReadAll(r.Body)
		if err != nil || !json.Valid(raw) {
			return in, nil, nil, platform.ErrInvalid
		}
		if err := json.Unmarshal(raw, &in); err != nil {
			return in, nil, nil, platform.ErrInvalid
		}
		return in, nil, nil, nil
	}
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		return support.CreateInput{}, nil, nil, platform.ErrInvalid
	}
	in = support.CreateInput{
		Category:   r.FormValue("category"),
		Message:    r.FormValue("message"),
		CampaignID: r.FormValue("campaignId"),
		OrderID:    r.FormValue("orderId"),
		Name:       r.FormValue("name"),
		Email:      r.FormValue("email"),
		Phone:      r.FormValue("phone"),
	}
	if r.MultipartForm == nil {
		return in, nil, nil, nil
	}
	var declared []string
	var bodies [][]byte
	for _, header := range r.MultipartForm.File["photos"] {
		file, err := header.Open()
		if err != nil {
			return in, nil, nil, err
		}
		body, err := io.ReadAll(io.LimitReader(file, support.MaxPhotoBytes+1))
		_ = file.Close()
		if err != nil {
			return in, nil, nil, err
		}
		declared = append(declared, header.Header.Get("Content-Type"))
		bodies = append(bodies, body)
	}
	return in, declared, bodies, nil
}

func writeSupport(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, platform.ErrRateLimited) {
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again later.", nil)
		return
	}
	var validation *platform.ValidationError
	if errors.As(err, &validation) {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Check the highlighted fields.", validation.Fields)
		return
	}
	writeDomain(w, r, err)
}