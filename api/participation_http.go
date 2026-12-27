package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/participation"
)

func registerParticipation(mux *http.ServeMux, authn *auth.Service, svc *participation.Service, origins BrowserOrigins) {
	h := &participationHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/participation", h.get)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/contact", h.contact)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/swap", h.swap)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/late-joiners/preview", h.preview)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/late-joiners", h.late)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/unused", h.unused)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/selection", h.selection)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/selection-commit", h.commit)
	mux.HandleFunc("POST /api/v1/admin/campaigns/{campaignId}/deadline", h.extend)
	mux.HandleFunc("POST /api/v1/admin/campaigns/{campaignId}/cancel", h.cancel)
	mux.HandleFunc("GET /api/v1/admin/campaigns/{campaignId}/unused", h.adminUnused)
	mux.HandleFunc("POST /api/v1/admin/campaigns/{campaignId}/settlements", h.settle)
	mux.HandleFunc("POST /api/v1/admin/campaigns/{campaignId}/close", h.closeOne)
	mux.HandleFunc("POST /api/v1/admin/deadlines/close", h.close)
}

type participationHTTP struct {
	authn  *auth.Service
	svc    *participation.Service
	origins BrowserOrigins
}

func (h *participationHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
	if origin := r.Header.Get("Origin"); origin != "" && !h.origins.Allows(origin) {
		writeError(w, r, http.StatusForbidden, "csrf", "Request was rejected.", nil)
		return auth.Principal{}, false
	}
	raw := readCookie(r, sessionCookieName)
	if mutate {
		if err := h.authn.CheckCSRF(r.Context(), raw, r.Header.Get("X-CSRF-Token")); err != nil {
			writeParticipation(w, r, err)
			return auth.Principal{}, false
		}
	}
	principal, err := h.authn.Principal(r.Context(), raw)
	if err != nil {
		writeParticipation(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *participationHTTP) get(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	view, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) contact(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body participation.ContactInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.CorrectContact(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), readCookie(r, sessionCookieName), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) swap(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body participation.SwapInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.Swap(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), readCookie(r, sessionCookieName), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) preview(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	var body participation.LateInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.PreviewLateJoiners(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) late(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body participation.LateInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.AddLateJoiners(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), r.Header.Get("Idempotency-Key"), readCookie(r, sessionCookieName), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *participationHTTP) unused(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	view, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view.Unused)
}

func (h *participationHTTP) selection(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if _, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId")); err != nil {
		writeParticipation(w, r, err)
		return
	}
	view, err := h.svc.SelectionGate(r.Context(), r.PathValue("id"), r.PathValue("campaignId"), r.URL.Query().Get("recipientId"))
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) commit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if _, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId")); err != nil {
		writeParticipation(w, r, err)
		return
	}
	var body struct {
		RecipientID string `json:"recipientId"`
	}
	if !decodeParticipation(w, r, &body) {
		return
	}
	if err := h.svc.CommitSelection(r.Context(), r.PathValue("id"), r.PathValue("campaignId"), body.RecipientID); err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"committed": true})
}

func (h *participationHTTP) extend(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body participation.DeadlineInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.ExtendDeadline(r.Context(), principal.UserID, r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) cancel(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body participation.CancelInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.Cancel(r.Context(), principal.UserID, r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) adminUnused(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	view, err := h.svc.AdminUnused(r.Context(), r.PathValue("campaignId"))
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *participationHTTP) settle(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r)
	if !ok {
		return
	}
	var body participation.SettlementInput
	if !decodeParticipation(w, r, &body) {
		return
	}
	view, err := h.svc.RecordSettlement(r.Context(), principal.UserID, r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *participationHTTP) closeOne(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	result, err := h.svc.CloseByID(r.Context(), r.PathValue("campaignId"))
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *participationHTTP) close(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r); !ok {
		return
	}
	results, err := h.svc.CloseDue(r.Context())
	if err != nil {
		writeParticipation(w, r, err)
		return
	}
	if results == nil {
		results = []participation.CloseResult{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"campaigns": results})
}

func (h *participationHTTP) admin(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	principal, ok := h.principal(w, r, r.Method != http.MethodGet)
	if !ok {
		return auth.Principal{}, false
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Varyaa Admin is required.", nil)
		return auth.Principal{}, false
	}
	return principal, true
}

func decodeParticipation(w http.ResponseWriter, r *http.Request, dest any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dest); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return false
	}
	return true
}

func writeParticipation(w http.ResponseWriter, r *http.Request, err error) {
	var item *participation.Error
	if errors.As(err, &item) {
		payload := map[string]any{"code": item.Code, "message": item.Message, "requestId": RequestID(r.Context())}
		if len(item.Fields) > 0 {
			payload["fields"] = item.Fields
		}
		writeJSON(w, item.Status, map[string]any{"error": payload})
		return
	}
	var priced *finance.Error
	if errors.As(err, &priced) {
		writeJSON(w, priced.Status, map[string]any{"error": map[string]any{"code": priced.Code, "message": priced.Message, "requestId": RequestID(r.Context())}})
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
