package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/catalogue"
	"varyaa/api/internal/platform"
)

func registerCatalogue(mux *http.ServeMux, authn *auth.Service, svc *catalogue.Service, origins BrowserOrigins) {
	h := &catalogueHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/catalogue/products", h.publicList)
	mux.HandleFunc("GET /api/v1/catalogue/products/{slug}", h.publicOne)
	mux.HandleFunc("GET /api/v1/catalogue/images/{id}", h.image)
	mux.HandleFunc("GET /api/v1/catalogue/bands", h.publicBands)
	mux.HandleFunc("GET /api/v1/catalogue/hr/products", h.hrList)
	mux.HandleFunc("POST /api/v1/enquiries", h.enquiry)
	mux.HandleFunc("GET /api/v1/admin/catalogue/products", h.adminProducts)
	mux.HandleFunc("POST /api/v1/admin/catalogue/products", h.createProduct)
	mux.HandleFunc("PATCH /api/v1/admin/catalogue/products/{id}", h.updateProduct)
	mux.HandleFunc("POST /api/v1/admin/catalogue/products/{id}/availability", h.availability)
	mux.HandleFunc("POST /api/v1/admin/catalogue/products/{id}/variants", h.variant)
	mux.HandleFunc("POST /api/v1/admin/catalogue/products/{id}/images", h.imageUpload)
	mux.HandleFunc("GET /api/v1/admin/catalogue/bands", h.bands)
	mux.HandleFunc("POST /api/v1/admin/catalogue/bands", h.createBand)
	mux.HandleFunc("GET /api/v1/admin/catalogue/occasions", h.occasions)
	mux.HandleFunc("POST /api/v1/admin/catalogue/occasions", h.createOccasion)
	mux.HandleFunc("GET /api/v1/admin/catalogue/pins", h.pins)
	mux.HandleFunc("POST /api/v1/admin/catalogue/pins", h.addPin)
	mux.HandleFunc("PATCH /api/v1/admin/catalogue/pins/{pin}", h.setPin)
	mux.HandleFunc("GET /api/v1/admin/settings", h.settings)
	mux.HandleFunc("PUT /api/v1/admin/settings", h.updateSettings)
	mux.HandleFunc("GET /api/v1/admin/enquiries", h.enquiries)
	mux.HandleFunc("PATCH /api/v1/admin/enquiries/{id}", h.updateEnquiry)
	mux.HandleFunc("GET /api/v1/admin/alerts", h.alerts)
	mux.HandleFunc("POST /api/v1/admin/alerts/{id}/read", h.readAlert)
}

type catalogueHTTP struct {
	authn  *auth.Service
	svc    *catalogue.Service
	origins BrowserOrigins
}

func (h *catalogueHTTP) admin(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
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
	if err != nil || !principal.Admin {
		if err == nil {
			err = platform.ErrForbidden
		}
		writeDomain(w, r, err)
		return auth.Principal{}, false
	}
	return principal, true
}

func (h *catalogueHTTP) publicList(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, err := h.svc.PublicList(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("category"), r.URL.Query().Get("occasion"), r.URL.Query().Get("band"), limit, offset)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": items})
}

func (h *catalogueHTTP) publicOne(w http.ResponseWriter, r *http.Request) {
	item, err := h.svc.PublicOne(r.Context(), r.PathValue("slug"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *catalogueHTTP) image(w http.ResponseWriter, r *http.Request) {
	content, body, err := h.svc.OpenPublicImage(r.Context(), r.PathValue("id"))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (h *catalogueHTTP) publicBands(w http.ResponseWriter, r *http.Request) {
	bands, err := h.svc.Bands(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	public := make([]map[string]any, 0, len(bands))
	for _, band := range bands {
		if !band.Active {
			continue
		}
		public = append(public, map[string]any{"id": band.ID, "label": band.Label, "availableGiftCount": band.AvailableGiftCount, "belowMinimum": band.BelowMinimum})
	}
	writeJSON(w, http.StatusOK, map[string]any{"bands": public})
}

func (h *catalogueHTTP) hrList(w http.ResponseWriter, r *http.Request) {
	principal, err := h.authn.Principal(r.Context(), readCookie(r, sessionCookieName))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	items, err := h.svc.HRListFor(r.Context(), principal.UserID)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": items})
}

func (h *catalogueHTTP) enquiry(w http.ResponseWriter, r *http.Request) {
	var body catalogue.Enquiry
	if !decodeJSON(w, r, &body) {
		return
	}
	id, err := h.svc.SubmitEnquiry(r.Context(), body, clientIP(r))
	if err != nil {
		if errors.Is(err, catalogue.ErrRate) {
			writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many enquiries. Try again later.", nil)
			return
		}
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id, "message": "Enquiry received."})
}

func (h *catalogueHTTP) adminProducts(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	items, err := h.svc.HRList(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": items})
}

func (h *catalogueHTTP) createProduct(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		SKU                  string                   `json:"sku"`
		Name                 string                   `json:"name"`
		Description          string                   `json:"description"`
		Category             string                   `json:"category"`
		BandID               string                   `json:"bandId"`
		OccasionIDs          []string                 `json:"occasionIds"`
		Bundle               []string                 `json:"bundle"`
		Fulfilment           string                   `json:"fulfilment"`
		CampaignPricePaise   int64                    `json:"campaignPricePaise"`
		VendorName           string                   `json:"vendorName"`
		VendorSKU            string                   `json:"vendorSku"`
		ProcurementCostPaise *int64                   `json:"procurementCostPaise"`
		GSTRateBps           *int                     `json:"gstRateBps"`
		HSN                  string                   `json:"hsn"`
		InternalNotes        string                   `json:"internalNotes"`
		Variants             []catalogue.VariantInput `json:"variants"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	id, err := h.svc.CreateProduct(r.Context(), principal.UserID, RequestID(r.Context()), catalogue.ProductInput{
		SKU: body.SKU, Name: body.Name, Description: body.Description, Category: body.Category, BandID: body.BandID,
		OccasionIDs: body.OccasionIDs, Bundle: body.Bundle, Fulfilment: body.Fulfilment, CampaignPricePaise: body.CampaignPricePaise,
		VendorName: body.VendorName, VendorSKU: body.VendorSKU, ProcurementCostPaise: body.ProcurementCostPaise,
		GSTRateBps: body.GSTRateBps, HSN: body.HSN, InternalNotes: body.InternalNotes, Variants: body.Variants,
	})
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *catalogueHTTP) updateProduct(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body catalogue.ProductInput
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	if err := h.svc.UpdateProduct(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), body); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) availability(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		InStock bool `json:"inStock"`
		Active  bool `json:"active"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.SetAvailability(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), body.InStock, body.Active); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) variant(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, true); !ok {
		return
	}
	var body struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.AddVariant(r.Context(), r.PathValue("id"), body.Name, body.Value); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) imageUpload(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Choose an image.", nil)
		return
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, 2_000_001))
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	id, err := h.svc.SaveImage(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), header.Header.Get("Content-Type"), body, true)
	if err != nil {
		if errors.Is(err, catalogue.ErrFile) || errors.Is(err, catalogue.ErrMismatch) {
			writeError(w, r, http.StatusUnprocessableEntity, "file_type", "Use a PNG, JPEG, or WebP image.", nil)
			return
		}
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *catalogueHTTP) bands(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	bands, err := h.svc.Bands(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"bands": bands})
}

func (h *catalogueHTTP) createBand(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Label       string `json:"label"`
		AmountPaise int64  `json:"amountPaise"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	id, err := h.svc.CreateBand(r.Context(), principal.UserID, RequestID(r.Context()), body.Label, body.AmountPaise)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *catalogueHTTP) occasions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	items, err := h.svc.Occasions(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"occasions": items})
}

func (h *catalogueHTTP) createOccasion(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body catalogue.Occasion
	if !decodeJSON(w, r, &body) {
		return
	}
	id, err := h.svc.CreateOccasion(r.Context(), principal.UserID, RequestID(r.Context()), body)
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (h *catalogueHTTP) pins(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	items, err := h.svc.Pins(r.Context(), r.URL.Query().Get("q"), r.URL.Query().Get("active") == "1")
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pins": items})
}

func (h *catalogueHTTP) addPin(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		PIN      string `json:"pin"`
		Locality string `json:"locality"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.AddPin(r.Context(), principal.UserID, RequestID(r.Context()), body.PIN, body.Locality); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *catalogueHTTP) setPin(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Active bool `json:"active"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.SetPinActive(r.Context(), principal.UserID, r.PathValue("pin"), RequestID(r.Context()), body.Active); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) settings(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	value, err := h.svc.Settings(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (h *catalogueHTTP) updateSettings(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body map[string]any
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.UpdateSettings(r.Context(), principal.UserID, RequestID(r.Context()), body); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) enquiries(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	items, err := h.svc.Enquiries(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enquiries": items})
}

func (h *catalogueHTTP) updateEnquiry(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.admin(w, r, true)
	if !ok {
		return
	}
	var body struct {
		Status        string `json:"status"`
		InternalNotes string `json:"internalNotes"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if err := h.svc.UpdateEnquiry(r.Context(), principal.UserID, r.PathValue("id"), body.Status, body.InternalNotes, RequestID(r.Context())); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *catalogueHTTP) alerts(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, false); !ok {
		return
	}
	items, err := h.svc.Alerts(r.Context())
	if err != nil {
		writeDomain(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"alerts": items})
}

func (h *catalogueHTTP) readAlert(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.admin(w, r, true); !ok {
		return
	}
	if err := h.svc.ReadAlert(r.Context(), r.PathValue("id")); err != nil {
		writeDomain(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
