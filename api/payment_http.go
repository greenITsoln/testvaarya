package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/payment"
)

func registerPayment(mux *http.ServeMux, authn *auth.Service, svc *payment.Service, origins BrowserOrigins) {
	h := &paymentHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/checkout/orders", h.create)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/checkout/confirm", h.confirm)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/payment", h.status)
	mux.HandleFunc("POST /api/v1/finance/{token}/checkout/orders", h.financeCreate)
	mux.HandleFunc("POST /api/v1/finance/{token}/checkout/confirm", h.financeConfirm)
	mux.HandleFunc("GET /api/v1/finance/{token}/payment", h.financeStatus)
	mux.HandleFunc("POST /api/v1/webhooks/razorpay", h.webhook)
	mux.HandleFunc("GET /api/v1/admin/payment-exceptions", h.exceptions)
	if svc.LocalSimulator() {
		mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/checkout/simulator", h.simulate)
		mux.HandleFunc("POST /api/v1/finance/{token}/checkout/simulator", h.financeSimulate)
	}
}

type paymentHTTP struct {
	authn  *auth.Service
	svc    *payment.Service
	origins BrowserOrigins
}

func (h *paymentHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writePayment(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writePayment(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *paymentHTTP) create(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		QuotationID string `json:"quotationId"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil || body.QuotationID == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	order, err := h.svc.CreateForCompany(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), body.QuotationID, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, order)
}

func (h *paymentHTTP) confirm(w http.ResponseWriter, r *http.Request) {
	_, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	orderID, paymentID, signature, ok := checkoutBody(w, r)
	if !ok {
		return
	}
	status, err := h.svc.AcknowledgeCheckout(r.Context(), r.PathValue("id"), r.PathValue("campaignId"), orderID, paymentID, signature)
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) status(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	status, err := h.svc.StatusForCompany(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) simulate(w http.ResponseWriter, r *http.Request) {
	_, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		ProviderOrderID string `json:"providerOrderId"`
		Outcome         string `json:"outcome"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	status, err := h.svc.Simulate(r.Context(), r.PathValue("id"), r.PathValue("campaignId"), body.ProviderOrderID, body.Outcome)
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) financeCreate(w http.ResponseWriter, r *http.Request) {
	if !h.financeOrigin(w, r) {
		return
	}
	order, err := h.svc.CreateForFinance(r.Context(), r.PathValue("token"))
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, order)
}

func (h *paymentHTTP) financeConfirm(w http.ResponseWriter, r *http.Request) {
	if !h.financeOrigin(w, r) {
		return
	}
	orderID, paymentID, signature, ok := checkoutBody(w, r)
	if !ok {
		return
	}
	status, err := h.svc.AcknowledgeForFinance(r.Context(), r.PathValue("token"), orderID, paymentID, signature)
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) financeStatus(w http.ResponseWriter, r *http.Request) {
	if !h.financeOrigin(w, r) {
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	status, err := h.svc.StatusForFinance(r.Context(), r.PathValue("token"))
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) financeSimulate(w http.ResponseWriter, r *http.Request) {
	if !h.financeOrigin(w, r) {
		return
	}
	var body struct {
		ProviderOrderID string `json:"providerOrderId"`
		Outcome         string `json:"outcome"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	status, err := h.svc.SimulateForFinance(r.Context(), r.PathValue("token"), body.ProviderOrderID, body.Outcome)
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *paymentHTTP) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	if err := h.svc.ProcessWebhook(r.Context(), body, r.Header.Get("X-Razorpay-Signature"), r.Header.Get("X-Razorpay-Event-Id")); err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *paymentHTTP) exceptions(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	items, err := h.svc.Exceptions(r.Context(), principal.UserID)
	if err != nil {
		writePayment(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exceptions": items})
}

func (h *paymentHTTP) financeOrigin(w http.ResponseWriter, r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return false
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	return true
}

func checkoutBody(w http.ResponseWriter, r *http.Request) (string, string, string, bool) {
	var body struct {
		ProviderOrderID   string `json:"providerOrderId"`
		ProviderPaymentID string `json:"providerPaymentId"`
		Signature         string `json:"signature"`
		RazorpayOrderID   string `json:"razorpay_order_id"`
		RazorpayPaymentID string `json:"razorpay_payment_id"`
		RazorpaySignature string `json:"razorpay_signature"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return "", "", "", false
	}
	if body.ProviderOrderID == "" {
		body.ProviderOrderID = body.RazorpayOrderID
	}
	if body.ProviderPaymentID == "" {
		body.ProviderPaymentID = body.RazorpayPaymentID
	}
	if body.Signature == "" {
		body.Signature = body.RazorpaySignature
	}
	return body.ProviderOrderID, body.ProviderPaymentID, body.Signature, true
}

func writePayment(w http.ResponseWriter, r *http.Request, err error) {
	var item *payment.Error
	if errors.As(err, &item) {
		writeJSON(w, item.Status, map[string]any{"error": map[string]any{"code": item.Code, "message": item.Message, "requestId": RequestID(r.Context())}})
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
