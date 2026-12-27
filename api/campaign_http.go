package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
)

func registerCampaigns(mux *http.ServeMux, authn *auth.Service, svc *campaign.Service, origins BrowserOrigins) {
	h := &campaignHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}/campaign-options", h.options)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns", h.list)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns", h.create)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}", h.get)
	mux.HandleFunc("PATCH /api/v1/companies/{id}/campaigns/{campaignId}", h.update)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/duplicate", h.duplicate)
	mux.HandleFunc("PUT /api/v1/companies/{id}/campaigns/{campaignId}/branding", h.branding)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/branding/logo", h.logo)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/branding/approval", h.approve)
	mux.HandleFunc("POST /api/v1/companies/{id}/campaigns/{campaignId}/branding/edit", h.editBranding)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/participants", h.participants)
	mux.HandleFunc("PUT /api/v1/companies/{id}/campaigns/{campaignId}/participants", h.replaceParticipants)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/budget-summary", h.summary)
	mux.HandleFunc("PUT /api/v1/companies/{id}/campaigns/{campaignId}/budget", h.budget)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/gifts", h.gifts)
	mux.HandleFunc("PUT /api/v1/companies/{id}/campaigns/{campaignId}/pool", h.pool)
	mux.HandleFunc("GET /api/v1/companies/{id}/campaigns/{campaignId}/readiness", h.readiness)
}

type campaignHTTP struct {
	authn  *auth.Service
	svc    *campaign.Service
	origins BrowserOrigins
}

func (h *campaignHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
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

func (h *campaignHTTP) options(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	options, err := h.svc.Options(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *campaignHTTP) list(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	size, _ := strconv.Atoi(query.Get("pageSize"))
	result, err := h.svc.List(r.Context(), principal.UserID, r.PathValue("id"), campaign.ListQuery{
		Q: query.Get("q"), Status: query.Get("status"), Occasion: query.Get("occasionId"),
		Period: query.Get("period"), Page: page, PageSize: size,
	})
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *campaignHTTP) create(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.CreateInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	body.IdempotencyKey = r.Header.Get("Idempotency-Key")
	item, err := h.svc.Create(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *campaignHTTP) get(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	item, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) update(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.DetailsInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := h.svc.UpdateDetails(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) duplicate(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.DuplicateInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	body.IdempotencyKey = r.Header.Get("Idempotency-Key")
	result, err := h.svc.Duplicate(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *campaignHTTP) branding(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.BrandingInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := h.svc.UpdateBranding(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) logo(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, (2<<20)+1))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	version, _ := strconv.Atoi(r.FormValue("version"))
	item, err := h.svc.SaveLogo(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), header.Header.Get("Content-Type"), body, version, r.FormValue("saveAsCompany") == "true", r.FormValue("approvePlacement") == "true", r.FormValue("greeting"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) approve(w http.ResponseWriter, r *http.Request) {
	h.versionAction(w, r, func(principal auth.Principal, version int) (campaign.Campaign, error) {
		return h.svc.Approve(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), version)
	})
}

func (h *campaignHTTP) editBranding(w http.ResponseWriter, r *http.Request) {
	h.versionAction(w, r, func(principal auth.Principal, version int) (campaign.Campaign, error) {
		return h.svc.EditBranding(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), version)
	})
}

func (h *campaignHTTP) versionAction(w http.ResponseWriter, r *http.Request, fn func(auth.Principal, int) (campaign.Campaign, error)) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Version int `json:"version"`
	}
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := fn(principal, body.Version)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) participants(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, _ := strconv.Atoi(r.URL.Query().Get("pageSize"))
	result, err := h.svc.Participants(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), page, size)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *campaignHTTP) replaceParticipants(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.ParticipantInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := h.svc.ReplaceParticipants(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) summary(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	result, err := h.svc.BudgetSummary(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *campaignHTTP) budget(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.BudgetInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := h.svc.UpdateBudget(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) gifts(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	result, err := h.svc.Gifts(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *campaignHTTP) pool(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body campaign.PoolInput
	if !decodeCampaign(w, r, &body) {
		return
	}
	item, err := h.svc.UpdatePool(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"), RequestID(r.Context()), body)
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *campaignHTTP) readiness(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	result, err := h.svc.Readiness(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("campaignId"))
	if err != nil {
		writeCampaign(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeCampaign(w http.ResponseWriter, r *http.Request, dest any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dest); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return false
	}
	return true
}

func writeCampaign(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, campaign.ErrStale):
		writeError(w, r, http.StatusConflict, "conflict", "This draft changed in another session. Refresh and continue from the saved copy.", nil)
	case errors.Is(err, campaign.ErrLocked):
		writeError(w, r, http.StatusConflict, "conflict", "This campaign can no longer be edited.", nil)
	default:
		WriteError(w, r, err)
	}
}
