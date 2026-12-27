package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/reporting"
)

func registerReporting(mux *http.ServeMux, authn *auth.Service, svc *reporting.Service, origins BrowserOrigins) {
	h := &reportingHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}/dashboard", h.companyDashboard)
	mux.HandleFunc("GET /api/v1/companies/{id}/exports/campaigns.csv", h.exportCampaigns)
	mux.HandleFunc("GET /api/v1/companies/{id}/exports/selections.csv", h.exportSelections)
	mux.HandleFunc("GET /api/v1/companies/{id}/exports/orders.csv", h.exportOrders)
	mux.HandleFunc("GET /api/v1/companies/{id}/exports/payments.csv", h.exportPayments)
	mux.HandleFunc("GET /api/v1/companies/{id}/exports/unused.csv", h.exportUnused)
	mux.HandleFunc("GET /api/v1/admin/overview", h.adminOverview)
	mux.HandleFunc("GET /api/v1/admin/audit", h.adminAudit)
	mux.HandleFunc("PUT /api/v1/admin/companies/{id}/notes", h.adminCompanyNotes)
}

type reportingHTTP struct {
	authn  *auth.Service
	svc    *reporting.Service
	origins BrowserOrigins
}

func (h *reportingHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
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

func (h *reportingHTTP) companyDashboard(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	query := h.listQuery(r)
	payload, err := h.svc.CompanyDashboard(r.Context(), principal.UserID, r.PathValue("id"), query)
	if err != nil {
		writeReporting(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *reportingHTTP) exportCampaigns(w http.ResponseWriter, r *http.Request)   { h.writeCSV(w, r, "campaigns.csv", h.svc.ExportCampaignsCSV) }
func (h *reportingHTTP) exportSelections(w http.ResponseWriter, r *http.Request) { h.writeCSV(w, r, "selections.csv", h.svc.ExportSelectionsCSV) }
func (h *reportingHTTP) exportOrders(w http.ResponseWriter, r *http.Request)     { h.writeCSV(w, r, "orders.csv", h.svc.ExportOrdersCSV) }
func (h *reportingHTTP) exportPayments(w http.ResponseWriter, r *http.Request)  { h.writeCSV(w, r, "payments.csv", h.svc.ExportPaymentsCSV) }
func (h *reportingHTTP) exportUnused(w http.ResponseWriter, r *http.Request)    { h.writeCSV(w, r, "unused.csv", h.svc.ExportUnusedCSV) }

type csvExporter func(context.Context, string, string, reporting.ListQuery) ([]byte, error)

func (h *reportingHTTP) writeCSV(w http.ResponseWriter, r *http.Request, filename string, export csvExporter) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, err := export(r.Context(), principal.UserID, r.PathValue("id"), h.listQuery(r))
	if err != nil {
		writeReporting(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *reportingHTTP) adminOverview(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	paidNo := strings.EqualFold(q.Get("paidNoInvoice"), "1") || strings.EqualFold(q.Get("paidNoInvoice"), "true")
	payload, err := h.svc.AdminOverview(r.Context(), principal.UserID, reporting.AdminOverviewQuery{
		CompanyID: strings.TrimSpace(q.Get("companyId")),
		Search:    strings.TrimSpace(q.Get("q")),
		PaymentStatus: strings.TrimSpace(q.Get("paymentStatus")),
		PaidNoInvoice: paidNo,
		Page: page,
		PageSize: queryInt(r, "pageSize", 25),
	})
	if err != nil {
		writeReporting(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *reportingHTTP) adminAudit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	payload, err := h.svc.ListAudit(r.Context(), principal.UserID, reporting.AuditQuery{
		Q: strings.TrimSpace(q.Get("q")),
		CompanyID: strings.TrimSpace(q.Get("companyId")),
		Page: page,
		PageSize: queryInt(r, "pageSize", 25),
	})
	if err != nil {
		writeReporting(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *reportingHTTP) adminCompanyNotes(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil || !json.Valid(raw) {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	var body struct {
		Notes string `json:"notes"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	if err := h.svc.SetAdminCompanyNotes(r.Context(), principal.UserID, r.PathValue("id"), body.Notes); err != nil {
		writeReporting(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *reportingHTTP) listQuery(r *http.Request) reporting.ListQuery {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	return reporting.ListQuery{
		Q: strings.TrimSpace(q.Get("q")),
		Status: strings.TrimSpace(q.Get("status")),
		Occasion: strings.TrimSpace(q.Get("occasionId")),
		Period: strings.TrimSpace(q.Get("period")),
		Page: page,
		PageSize: queryInt(r, "pageSize", 20),
	}
}

func writeReporting(w http.ResponseWriter, r *http.Request, err error) {
	var validation *platform.ValidationError
	if errorsAsValidation(err, &validation) {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Check the highlighted fields.", validation.Fields)
		return
	}
	writeDomain(w, r, err)
}

func errorsAsValidation(err error, target **platform.ValidationError) bool {
	if err == nil {
		return false
	}
	if v, ok := err.(*platform.ValidationError); ok {
		*target = v
		return true
	}
	return false
}