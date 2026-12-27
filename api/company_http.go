package api

import (
	"errors"
	"io"
	"net/http"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/company"
)

func registerCompany(mux *http.ServeMux, authn *auth.Service, svc *company.Service, origins BrowserOrigins) {
	h := &companyHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}", h.profile)
	mux.HandleFunc("PATCH /api/v1/companies/{id}", h.updateProfile)
	mux.HandleFunc("GET /api/v1/companies/{id}/team", h.team)
	mux.HandleFunc("POST /api/v1/companies/{id}/team", h.addTeam)
	mux.HandleFunc("PATCH /api/v1/companies/{id}/team/{membershipId}", h.changeRole)
	mux.HandleFunc("POST /api/v1/companies/{id}/team/{membershipId}/deactivate", h.deactivate)
	mux.HandleFunc("POST /api/v1/companies/{id}/team/{membershipId}/make-owner", h.makeOwner)
	mux.HandleFunc("GET /api/v1/companies/{id}/offices", h.offices)
	mux.HandleFunc("POST /api/v1/companies/{id}/offices", h.addOffice)
	mux.HandleFunc("PATCH /api/v1/companies/{id}/offices/{officeId}", h.updateOffice)
	mux.HandleFunc("DELETE /api/v1/companies/{id}/offices/{officeId}", h.deleteOffice)
	mux.HandleFunc("GET /api/v1/companies/{id}/billing", h.billing)
	mux.HandleFunc("PUT /api/v1/companies/{id}/billing", h.updateBilling)
	mux.HandleFunc("PUT /api/v1/companies/{id}/greeting", h.greeting)
	mux.HandleFunc("POST /api/v1/companies/{id}/logo", h.logo)
	mux.HandleFunc("GET /api/v1/companies/{id}/files/{fileId}", h.file)
	mux.HandleFunc("GET /api/v1/admin/companies", h.adminFind)
	mux.HandleFunc("GET /api/v1/admin/companies/{id}", h.adminCompany)
	mux.HandleFunc("POST /api/v1/admin/companies/{id}/hr-contact", h.adminHR)
	mux.HandleFunc("POST /api/v1/admin/companies/{id}/recover", h.adminRecover)
}

type companyHTTP struct {
	authn  *auth.Service
	svc    *company.Service
	origins BrowserOrigins
}

func (h *companyHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeDomain(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeDomain(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *companyHTTP) profile(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	profile, err := h.svc.Profile(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (h *companyHTTP) updateProfile(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		LegalName   string `json:"legalName"`
		DisplayName string `json:"displayName"`
		Website     string `json:"website"`
		CompanySize string `json:"companySize"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	profile, err := h.svc.UpdateProfile(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), body.LegalName, body.DisplayName, body.Website, body.CompanySize)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (h *companyHTTP) team(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	members, err := h.svc.Team(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (h *companyHTTP) addTeam(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	member, link, err := h.svc.AddTeammate(r.Context(), principal.UserID, r.PathValue("id"), body.Email, body.Role, RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"member": member, "onboardingPath": link, "instructions": "Ask this person to sign in with their work email. Access starts after they verify the login code."})
}

func (h *companyHTTP) changeRole(w http.ResponseWriter, r *http.Request) {
	h.roleChange(w, r, "")
}

func (h *companyHTTP) makeOwner(w http.ResponseWriter, r *http.Request) {
	h.roleChange(w, r, company.RoleOwner)
}

func (h *companyHTTP) roleChange(w http.ResponseWriter, r *http.Request, forced string) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	next := forced
	if next == "" {
		var body struct {
			Role string `json:"role"`
		}
		if !decodeJSON(w, r, &body) {
			return
		}
		next = body.Role
	}
	err := h.svc.ChangeRole(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("membershipId"), next, RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) deactivate(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	err := h.svc.Deactivate(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("membershipId"), RequestID(r.Context()), readCookie(r, sessionCookieName))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) offices(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	offices, err := h.svc.Offices(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"offices": offices})
}

func (h *companyHTTP) addOffice(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var office company.Office
	if !decodeJSON(w, r, &office) {
		return
	}
	saved, err := h.svc.AddOffice(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), office)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *companyHTTP) updateOffice(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var office company.Office
	if !decodeJSON(w, r, &office) {
		return
	}
	saved, err := h.svc.UpdateOffice(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("officeId"), RequestID(r.Context()), office)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *companyHTTP) deleteOffice(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if err := h.svc.DeactivateOffice(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("officeId"), RequestID(r.Context())); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) billing(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	bill, err := h.svc.Billing(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bill)
}

func (h *companyHTTP) updateBilling(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var bill company.Billing
	if !decodeJSON(w, r, &bill) {
		return
	}
	saved, err := h.svc.UpdateBilling(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), readCookie(r, sessionCookieName), bill)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *companyHTTP) greeting(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Greeting string `json:"greeting"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.UpdateGreeting(r.Context(), principal.UserID, r.PathValue("id"), body.Greeting, RequestID(r.Context())); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) logo(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(h.svcMax()); err != nil {
		writeError(w, r, http.StatusRequestEntityTooLarge, "file_too_large", "That file is too large.", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Choose a logo file.", nil)
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, h.svcMax()+1))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	declared := header.Header.Get("Content-Type")
	id, err := h.svc.SaveLogo(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), declared, body)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"fileId": id})
}

func (h *companyHTTP) file(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	content, body, err := h.svc.OpenFile(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("fileId"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline; filename=\"logo\"")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *companyHTTP) adminFind(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	companies, err := h.svc.AdminFind(r.Context(), principal.UserID, r.URL.Query().Get("q"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"companies": companies})
}

func (h *companyHTTP) adminCompany(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	profile, members, err := h.svc.AdminCompany(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"company": profile, "members": members})
}

func (h *companyHTTP) adminHR(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		UserID      string `json:"userId"`
		Phone       string `json:"phone"`
		Designation string `json:"designation"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.AdminHRContact(r.Context(), principal.UserID, r.PathValue("id"), body.UserID, body.Phone, body.Designation, RequestID(r.Context())); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) adminRecover(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		MembershipID string `json:"membershipId"`
		Reason       string `json:"reason"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.AdminRecover(r.Context(), principal.UserID, r.PathValue("id"), body.MembershipID, body.Reason, RequestID(r.Context())); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *companyHTTP) svcMax() int64 { return 2_000_001 }

func writeDomain(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, company.ErrOfficeLimit):
		writeError(w, r, http.StatusConflict, "office_limit", "A company can save three active offices.", nil)
	case errors.Is(err, company.ErrLastOwner):
		writeError(w, r, http.StatusConflict, "last_owner", "The company must keep one active owner.", nil)
	case errors.Is(err, company.ErrFileType):
		writeError(w, r, http.StatusUnprocessableEntity, "file_type", "Use a PNG, JPEG, or WebP logo.", nil)
	case errors.Is(err, company.ErrFileMismatch):
		writeError(w, r, http.StatusUnprocessableEntity, "file_mismatch", "The file contents do not match its type.", nil)
	case errors.Is(err, company.ErrFileSize):
		writeError(w, r, http.StatusRequestEntityTooLarge, "file_too_large", "That file is too large.", nil)
	case errors.Is(err, company.ErrAreaUnconfigured):
		writeError(w, r, http.StatusUnprocessableEntity, "service_area_unconfigured", "Delivery PINs are not configured.", nil)
	default:
		var failure *auth.Failure
		if errors.As(err, &failure) {
			status := http.StatusUnauthorized
			if failure.Code == "fresh_otp_required" || failure.Code == "csrf" {
				status = http.StatusForbidden
			}
			writeError(w, r, status, failure.Code, failure.Message, nil)
			return
		}
		WriteError(w, r, err)
	}
}
