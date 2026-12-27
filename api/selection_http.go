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
	"varyaa/api/internal/selection"
)

func registerSelection(mux *http.ServeMux, authn *auth.Service, svc *selection.Service, origins BrowserOrigins, webOrigin string) {
	h := &selectionHTTP{authn: authn, svc: svc, origins: origins, webOrigin: webOrigin}
	mux.HandleFunc("GET /api/v1/recipient/campaigns", h.campaigns)
	mux.HandleFunc("GET /api/v1/recipient/campaigns/{campaignId}", h.campaign)
	mux.HandleFunc("GET /api/v1/recipient/campaigns/{campaignId}/gifts", h.gifts)
	mux.HandleFunc("GET /api/v1/recipient/campaigns/{campaignId}/gifts/{productId}", h.gift)
	mux.HandleFunc("GET /api/v1/recipient/campaigns/{campaignId}/logo", h.logo)
	mux.HandleFunc("POST /api/v1/recipient/campaigns/{campaignId}/delivery", h.delivery)
	mux.HandleFunc("POST /api/v1/recipient/campaigns/{campaignId}/confirm", h.confirm)
	mux.HandleFunc("POST /api/v1/recipient/campaigns/{campaignId}/replace", h.replace)
	mux.HandleFunc("POST /api/v1/recipient/campaigns/{campaignId}/thank-you", h.thank)
	mux.HandleFunc("GET /api/v1/recipient/orders", h.orders)
	mux.HandleFunc("GET /api/v1/recipient/orders/{orderId}", h.order)
	mux.HandleFunc("GET /api/v1/admin/communications", h.adminCommunications)
	mux.HandleFunc("GET /api/v1/admin/communications/pending-recipients.csv", h.adminPendingRecipientsCSV)
	mux.HandleFunc("POST /api/v1/admin/communications/{campaignId}/{recipientId}/mark", h.adminMarkCommunication)
	mux.HandleFunc("GET /api/v1/admin/orders", h.adminOrders)
	mux.HandleFunc("GET /api/v1/admin/orders/export.csv", h.adminOrdersCSV)
	mux.HandleFunc("GET /api/v1/admin/orders/labels.pdf", h.adminLabelsPDF)
	mux.HandleFunc("GET /api/v1/admin/orders/packing.pdf", h.adminPackingPDF)
	mux.HandleFunc("GET /api/v1/admin/orders/procurement-summary", h.adminProcurement)
	mux.HandleFunc("GET /api/v1/admin/orders/{orderId}", h.adminOrder)
	mux.HandleFunc("POST /api/v1/admin/orders/bulk-status", h.adminBulkStatus)
	mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/status", h.status)
	mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/delivery-attempts", h.adminDeliveryAttempt)
	mux.HandleFunc("POST /api/v1/admin/orders/{orderId}/digital-fulfillment", h.adminDigitalFulfillment)
}

type selectionHTTP struct {
	authn     *auth.Service
	svc       *selection.Service
	origins   BrowserOrigins
	webOrigin string
}

func (h *selectionHTTP) recipient(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeSelection(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeSelection(w, r, err)
		return auth.Principal{}, false
	}
	if principal.Audience != "recipient" {
		writeError(w, r, http.StatusForbidden, "forbidden", "This action is not available.", nil)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *selectionHTTP) campaigns(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	items, err := h.svc.Campaigns(r.Context(), principal.Email)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	payload := map[string]any{"campaigns": items}
	if len(items) == 0 {
		payload["message"] = selection.NoCampaignMessage
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *selectionHTTP) campaign(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	item, err := h.svc.Campaign(r.Context(), principal.Email, r.PathValue("campaignId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) gifts(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	page, err := h.svc.Gifts(r.Context(), principal.Email, r.PathValue("campaignId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *selectionHTTP) gift(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	item, err := h.svc.Gift(r.Context(), principal.Email, r.PathValue("campaignId"), r.PathValue("productId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) logo(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	body, content, err := h.svc.Logo(r.Context(), principal.Email, r.PathValue("campaignId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *selectionHTTP) delivery(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, true)
	if !ok {
		return
	}
	var body struct {
		PIN string `json:"pin"`
	}
	if !decodeSelection(w, r, &body) {
		return
	}
	result, err := h.svc.ValidateDelivery(r.Context(), principal.Email, r.PathValue("campaignId"), body.PIN)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *selectionHTTP) confirm(w http.ResponseWriter, r *http.Request) {
	h.bind(w, r, false)
}

func (h *selectionHTTP) replace(w http.ResponseWriter, r *http.Request) {
	h.bind(w, r, true)
}

func (h *selectionHTTP) bind(w http.ResponseWriter, r *http.Request, replace bool) {
	principal, ok := h.recipient(w, r, true)
	if !ok {
		return
	}
	var body selection.ConfirmInput
	if !decodeSelection(w, r, &body) {
		return
	}
	if body.IdempotencyKey == "" {
		body.IdempotencyKey = r.Header.Get("Idempotency-Key")
	}
	var view selection.OrderView
	var err error
	if replace {
		view, err = h.svc.Replace(r.Context(), principal.Email, r.PathValue("campaignId"), principal.UserID, body)
	} else {
		view, err = h.svc.Confirm(r.Context(), principal.Email, r.PathValue("campaignId"), principal.UserID, body)
	}
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	status := http.StatusCreated
	if view.Repeated {
		status = http.StatusOK
	}
	writeJSON(w, status, view)
}

func (h *selectionHTTP) thank(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, true)
	if !ok {
		return
	}
	view, err := h.svc.Thank(r.Context(), principal.Email, r.PathValue("campaignId"), principal.UserID)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *selectionHTTP) orders(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	items, err := h.svc.Orders(r.Context(), principal.Email)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orders": items})
}

func (h *selectionHTTP) order(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.recipient(w, r, false)
	if !ok {
		return
	}
	item, err := h.svc.Order(r.Context(), principal.Email, r.PathValue("orderId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) admin(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeSelection(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil || !principal.Admin {
		if err == nil {
			err = platform.ErrForbidden
		}
		writeSelection(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *selectionHTTP) adminExportQuery(r *http.Request) selection.AdminExportQuery {
	q := r.URL.Query()
	query := selection.AdminExportQuery{
		CompanyID: q.Get("companyId"), CampaignID: q.Get("campaignId"), Status: q.Get("status"),
		DeliveryMode: q.Get("deliveryMode"), Search: q.Get("q"), OfficeID: q.Get("officeId"),
	}
	if q.Get("skipSelected") == "1" || q.Get("skipSelected") == "true" {
		query.SkipSelected = true
	}
	if raw := strings.TrimSpace(q.Get("orderIds")); raw != "" {
		query.OrderIDs = strings.Split(raw, ",")
	}
	return query
}

func (h *selectionHTTP) adminOrdersCSV(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	body, err := h.svc.AdminOrdersCSV(r.Context(), h.adminExportQuery(r))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="orders-export.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *selectionHTTP) adminLabelsPDF(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	query := h.adminExportQuery(r)
	body, name, err := h.svc.AdminLabelsPDF(r.Context(), query)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeOrderPDF(w, name, body)
}

func (h *selectionHTTP) adminPackingPDF(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	body, name, err := h.svc.AdminPackingPDF(r.Context(), h.adminExportQuery(r))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeOrderPDF(w, name, body)
}

func (h *selectionHTTP) adminProcurement(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	summary, err := h.svc.AdminProcurementSummary(r.Context(), h.adminExportQuery(r))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func writeOrderPDF(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+strings.ReplaceAll(name, `"`, "")+`.pdf"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *selectionHTTP) adminCommQuery(r *http.Request) selection.AdminCommQuery {
	q := r.URL.Query()
	query := selection.AdminCommQuery{
		CompanyID: q.Get("companyId"), CampaignID: q.Get("campaignId"), InvitationStatus: q.Get("invitationStatus"),
		WebOrigin: h.webOrigin,
	}
	if q.Get("pendingSelection") == "1" || q.Get("pendingSelection") == "true" {
		query.PendingSelection = true
	}
	if q.Get("reminderDue") == "1" || q.Get("reminderDue") == "true" {
		query.ReminderDue = true
	}
	if q.Get("reminderNotDue") == "1" || q.Get("reminderNotDue") == "true" {
		query.ReminderNotDue = true
	}
	page := 1
	if raw := q.Get("page"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			page = parsed
		}
	}
	size := 25
	if raw := q.Get("pageSize"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			size = parsed
		}
	}
	query.Page, query.PageSize = page, size
	return query
}

func (h *selectionHTTP) adminCommunications(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	pageView, err := h.svc.AdminCommunications(r.Context(), h.adminCommQuery(r))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageView)
}

func (h *selectionHTTP) adminPendingRecipientsCSV(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	body, err := h.svc.AdminPendingRecipientsCSV(r.Context(), h.adminCommQuery(r))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="not-yet-chosen.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *selectionHTTP) adminMarkCommunication(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body selection.MarkCommunicationInput
	if !decodeSelection(w, r, &body) {
		return
	}
	if body.IdempotencyKey == "" {
		body.IdempotencyKey = r.Header.Get("Idempotency-Key")
	}
	result, err := h.svc.MarkCommunication(r.Context(), principal.UserID, r.PathValue("campaignId"), r.PathValue("recipientId"), body, RequestID(r.Context()))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *selectionHTTP) adminOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	query := r.URL.Query()
	page := 1
	if raw := query.Get("page"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			page = parsed
		}
	}
	size := 25
	if raw := query.Get("pageSize"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			size = parsed
		}
	}
	pageView, err := h.svc.AdminOrders(r.Context(), selection.AdminListQuery{
		CompanyID: query.Get("companyId"), CampaignID: query.Get("campaignId"), Status: query.Get("status"),
		DeliveryMode: query.Get("deliveryMode"), Search: query.Get("q"), Page: page, PageSize: size,
	})
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageView)
}

func (h *selectionHTTP) adminOrder(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	item, err := h.svc.AdminOrder(r.Context(), r.PathValue("orderId"))
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) adminBulkStatus(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body selection.BulkStatusInput
	if !decodeSelection(w, r, &body) {
		return
	}
	if body.IdempotencyKey == "" {
		body.IdempotencyKey = r.Header.Get("Idempotency-Key")
	}
	result, err := h.svc.BulkSetOrderStatus(r.Context(), principal.UserID, body)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *selectionHTTP) adminDeliveryAttempt(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body selection.DeliveryAttemptInput
	if !decodeSelection(w, r, &body) {
		return
	}
	item, err := h.svc.RecordDeliveryAttempt(r.Context(), principal.UserID, r.PathValue("orderId"), body)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) adminDigitalFulfillment(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body selection.DigitalFulfillInput
	if !decodeSelection(w, r, &body) {
		return
	}
	item, err := h.svc.MarkDigitalFulfilled(r.Context(), principal.UserID, r.PathValue("orderId"), body)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *selectionHTTP) status(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Status        string `json:"status"`
		Note          string `json:"note"`
		ExpectedAt    string `json:"expectedUpdatedAt"`
	}
	if !decodeSelection(w, r, &body) {
		return
	}
	view, err := h.svc.SetOrderStatusWithGuard(r.Context(), principal.UserID, r.PathValue("orderId"), body.Status, body.Note, body.ExpectedAt)
	if err != nil {
		writeSelection(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func decodeSelection(w http.ResponseWriter, r *http.Request, dest any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dest); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return false
	}
	return true
}

func writeSelection(w http.ResponseWriter, r *http.Request, err error) {
	var item *selection.Error
	if errors.As(err, &item) {
		payload := map[string]any{"code": item.Code, "message": item.Message, "requestId": RequestID(r.Context())}
		if len(item.Fields) > 0 {
			payload["fields"] = item.Fields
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
