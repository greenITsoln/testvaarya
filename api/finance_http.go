package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/participation"
)

func registerFinance(mux *http.ServeMux, authn *auth.Service, svc *finance.Service, parts *participation.Service, origins BrowserOrigins) {
	h := &financeHTTP{authn: authn, svc: svc, parts: parts, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/billing-preview", h.preview)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/billing", h.billing)
	mux.HandleFunc("PUT /api/v1/companies/{id}/campaigns/{campaignId}/billing", h.saveBilling)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/pricing-readiness", h.preview)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/quotation-preview", h.draftPDF)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/submit", h.submit)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/quotations", h.list)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/quotations/{quoteId}", h.get)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/quotations/{quoteId}/pdf", h.pdf)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/quotations/{quoteId}/finance-link", h.regenerate)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/return-to-draft", h.edit)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/quotations/{quoteId}/revise", h.edit)
	mux.HandleFunc("GET /api/v1/finance/{token}", h.finance)
	mux.HandleFunc("GET /api/v1/finance/{token}/pdf", h.financePDF)
	mux.HandleFunc("GET /api/v1/admin/pricing", h.adminPricing)
	mux.HandleFunc("PUT /api/v1/admin/pricing", h.savePricing)
	mux.HandleFunc("GET /api/v1/admin/quotations", h.adminQuotes)
	mux.HandleFunc("GET /api/v1/admin/finance/campaigns", h.adminFinance)
	mux.HandleFunc("POST /api/v1/admin/campaigns/{campaignId}/invoices", h.adminUploadInvoice)
	mux.HandleFunc("GET /api/v1/admin/invoices/{invoiceId}/pdf", h.adminInvoicePDF)
	mux.HandleFunc("GET /api/v1/companies/{id}/finance/reports", h.companyFinance)
	mux.HandleFunc("GET /api/v1/companies/{id}/invoices/{invoiceId}/pdf", h.companyInvoicePDF)
}

type financeHTTP struct {
	authn  *auth.Service
	svc    *finance.Service
	parts  *participation.Service
	origins BrowserOrigins
}

func (h *financeHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeFinance(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeFinance(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *financeHTTP) preview(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	view, err := h.svc.Preview(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *financeHTTP) billing(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	bill, err := h.svc.Billing(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, bill)
}

func (h *financeHTTP) saveBilling(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var bill finance.Billing
	if err := json.NewDecoder(r.Body).Decode(&bill); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	saved, err := h.svc.SaveBilling(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), readCookie(r, sessionCookieName), bill)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *financeHTTP) submit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body finance.SubmitInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	quote, err := h.svc.Submit(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), r.Header.Get("Idempotency-Key"), body)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, quote)
}

func (h *financeHTTP) list(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	items, err := h.svc.List(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quotations": items})
}

func (h *financeHTTP) get(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	quote, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("quoteId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	if quote.CampaignID != r.PathValue("campaignId") {
		writeError(w, r, http.StatusNotFound, "not_found", "Resource unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, quote)
}

func (h *financeHTTP) pdf(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, reference, err := h.svc.PDF(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("quoteId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writePDF(w, reference, body)
}

func (h *financeHTTP) draftPDF(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, err := h.svc.DraftPDF(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writePDF(w, "draft-quotation", body)
}

func (h *financeHTTP) regenerate(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	quote, err := h.svc.RegenerateLink(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("quoteId"), RequestID(r.Context()))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, quote)
}

func (h *financeHTTP) edit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Version int  `json:"version"`
		Confirm bool `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	campaignID := r.PathValue("campaignId")
	if campaignID == "" {
		quote, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("quoteId"))
		if err != nil {
			writeFinance(w, r, err)
			return
		}
		campaignID = quote.CampaignID
	}
	if err := h.svc.ReturnToDraft(r.Context(), principal.UserID, r.PathValue("id"), campaignID, RequestID(r.Context()), body.Version, body.Confirm); err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "draft", "message": "The active quotation and its finance link are no longer payable. Submit again to issue a new quotation version."})
}

func (h *financeHTTP) finance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	view, err := h.svc.Finance(r.Context(), r.PathValue("token"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *financeHTTP) financePDF(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	body, reference, err := h.svc.FinancePDF(r.Context(), r.PathValue("token"))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writePDF(w, reference, body)
}

func (h *financeHTTP) adminPricing(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	pricing, err := h.svc.Pricing(r.Context(), principal.UserID)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pricing)
}

func (h *financeHTTP) savePricing(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	var pricing finance.Pricing
	if err := json.NewDecoder(r.Body).Decode(&pricing); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	if err := h.svc.SavePricing(r.Context(), principal.UserID, RequestID(r.Context()), pricing); err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (h *financeHTTP) adminFinance(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	page, err := h.svc.AdminFinanceDashboard(r.Context(), principal.UserID, finance.AdminFinanceQuery{
		CompanyID:     r.URL.Query().Get("companyId"),
		CampaignID:    r.URL.Query().Get("campaignId"),
		PaymentStatus: r.URL.Query().Get("paymentStatus"),
		InvoiceStatus: r.URL.Query().Get("invoiceStatus"),
		PaidNoInvoice: r.URL.Query().Get("paidNoInvoice") == "1" || r.URL.Query().Get("paidNoInvoice") == "true",
		Page:          queryInt(r, "page", 1),
		PageSize:      queryInt(r, "pageSize", 25),
	})
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *financeHTTP) adminUploadInvoice(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	if err := r.ParseMultipartForm(12 << 20); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid upload", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Choose a PDF file.", nil)
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 10_485_761))
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	invoice, err := h.svc.UploadTaxInvoice(r.Context(), principal.UserID, r.PathValue("campaignId"), RequestID(r.Context()), finance.UploadInvoiceInput{
		InvoiceNumber: r.FormValue("invoiceNumber"),
		InvoiceDate:   r.FormValue("invoiceDate"),
		Notes:         r.FormValue("notes"),
	}, header.Header.Get("Content-Type"), body)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, invoice)
}

func (h *financeHTTP) adminInvoicePDF(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	body, name, err := h.svc.OpenTaxInvoice(r.Context(), principal.UserID, "", r.PathValue("invoiceId"), true)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writePDF(w, name, body)
}

func (h *financeHTTP) companyFinance(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	var include func(context.Context, string, string) (*finance.CampaignUnused, error)
	if h.parts != nil {
		include = func(ctx context.Context, companyID, campaignID string) (*finance.CampaignUnused, error) {
			unused, err := h.parts.UnusedForCompany(ctx, principal.UserID, companyID, campaignID)
			if err != nil {
				return nil, err
			}
			out := &finance.CampaignUnused{
				HistoricalPrincipalPaise:  unused.HistoricalPrincipalPaise,
				OutstandingPrincipalPaise: unused.OutstandingPrincipalPaise,
				Preference:                unused.Preference,
			}
			if unused.Settlement != nil {
				out.SettlementType = unused.Settlement.Type
				out.SettlementStatus = unused.Settlement.Status
				out.SettlementAmountPaise = unused.Settlement.AmountPaise
			}
			return out, nil
		}
	}
	report, err := h.svc.CompanyFinanceReport(r.Context(), principal.UserID, r.PathValue("id"), include)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *financeHTTP) companyInvoicePDF(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, name, err := h.svc.OpenTaxInvoice(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("invoiceId"), false)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writePDF(w, name, body)
}

func (h *financeHTTP) adminQuotes(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	items, err := h.svc.AdminQuotes(r.Context(), principal.UserID)
	if err != nil {
		writeFinance(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"quotations": items})
}

func writePDF(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+strings.ReplaceAll(name, "\"", "")+".pdf\"")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func queryInt(r *http.Request, key string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func writeFinance(w http.ResponseWriter, r *http.Request, err error) {
	var item *finance.Error
	if errors.As(err, &item) {
		payload := map[string]any{"code": item.Code, "message": item.Message, "requestId": RequestID(r.Context())}
		if len(item.Fields) > 0 {
			payload["fields"] = item.Fields
		}
		if item.Issues != nil {
			payload["issues"] = item.Issues
		}
		writeJSON(w, item.Status, map[string]any{"error": payload})
		return
	}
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
