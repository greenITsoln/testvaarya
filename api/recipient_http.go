package api

import (
	"errors"
	"net/http"
	"strconv"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/recipient"
)

func registerRecipients(mux *http.ServeMux, authn *auth.Service, svc *recipient.Service, origins BrowserOrigins) {
	h := &recipientHTTP{authn: authn, svc: svc, origins: origins}
	mux.HandleFunc("GET /api/v1/companies/{id}/recipients", h.list)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipients", h.create)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipients/{recipientId}", h.get)
	mux.HandleFunc("PATCH /api/v1/companies/{id}/recipients/{recipientId}", h.update)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipients/{recipientId}/activate", h.activate)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipients/{recipientId}/deactivate", h.deactivate)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-options", h.options)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-template.csv", h.templateCSV)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-template.xlsx", h.templateXLSX)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-export.csv", h.export)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipient-imports", h.preview)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-imports/{batchId}", h.batch)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipient-imports/{batchId}/confirm", h.confirm)
	mux.HandleFunc("POST /api/v1/companies/{id}/recipient-imports/{batchId}/cancel", h.cancel)
	mux.HandleFunc("GET /api/v1/companies/{id}/recipient-imports/{batchId}/errors.csv", h.errors)
	mux.HandleFunc("GET /api/v1/admin/companies/{id}/employees.csv", h.adminExport)
}

type recipientHTTP struct {
	authn  *auth.Service
	svc    *recipient.Service
	origins BrowserOrigins
}

func (h *recipientHTTP) principal(w http.ResponseWriter, r *http.Request, mutate bool) (auth.Principal, bool) {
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

func (h *recipientHTTP) list(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	query := r.URL.Query()
	page, _ := strconv.Atoi(query.Get("page"))
	size, _ := strconv.Atoi(query.Get("pageSize"))
	pageResult, err := h.svc.List(r.Context(), principal.UserID, r.PathValue("id"), recipient.ListQuery{
		Q: query.Get("q"), Status: query.Get("status"), BudgetGroup: query.Get("budgetGroup"),
		Department: query.Get("department"), BandID: query.Get("bandId"), Page: page, PageSize: size,
		Sort: query.Get("sort"), Order: query.Get("order"),
	})
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResult)
}

func (h *recipientHTTP) get(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	item, err := h.svc.Get(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("recipientId"))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *recipientHTTP) create(w http.ResponseWriter, r *http.Request) {
	h.save(w, r, "")
}

func (h *recipientHTTP) update(w http.ResponseWriter, r *http.Request) {
	h.save(w, r, r.PathValue("recipientId"))
}

func (h *recipientHTTP) save(w http.ResponseWriter, r *http.Request, recipientID string) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body recipientBody
	if !decodeJSON(w, r, &body) {
		return
	}
	var item recipient.Recipient
	var err error
	if recipientID == "" {
		item, err = h.svc.Create(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), body.input())
	} else {
		item, err = h.svc.Update(r.Context(), principal.UserID, r.PathValue("id"), recipientID, RequestID(r.Context()), body.input())
	}
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	status := http.StatusOK
	if recipientID == "" {
		status = http.StatusCreated
	}
	writeJSON(w, status, item)
}

func (h *recipientHTTP) activate(w http.ResponseWriter, r *http.Request) {
	h.setActive(w, r, true)
}

func (h *recipientHTTP) deactivate(w http.ResponseWriter, r *http.Request) {
	h.setActive(w, r, false)
}

func (h *recipientHTTP) setActive(w http.ResponseWriter, r *http.Request, active bool) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	item, err := h.svc.SetActive(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("recipientId"), RequestID(r.Context()), active)
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *recipientHTTP) options(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	options, err := h.svc.Options(r.Context(), principal.UserID, r.PathValue("id"))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (h *recipientHTTP) templateCSV(w http.ResponseWriter, r *http.Request) {
	h.template(w, r, "csv", "recipient-template.csv", "text/csv; charset=utf-8")
}

func (h *recipientHTTP) templateXLSX(w http.ResponseWriter, r *http.Request) {
	h.template(w, r, "xlsx", "recipient-template.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
}

func (h *recipientHTTP) template(w http.ResponseWriter, r *http.Request, kind, filename, contentType string) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, err := h.svc.Template(r.Context(), principal.UserID, r.PathValue("id"), kind)
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeAttachment(w, contentType, filename, body)
}

func (h *recipientHTTP) export(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, err := h.svc.Export(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeAttachment(w, "text/csv; charset=utf-8", "employees.csv", body)
}

func (h *recipientHTTP) adminExport(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	if !principal.Admin {
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
		return
	}
	body, err := h.svc.AdminExport(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeAttachment(w, "text/csv; charset=utf-8", "employees.csv", body)
}

func (h *recipientHTTP) preview(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if err := r.ParseMultipartForm(h.svcMax()); err != nil {
		writeError(w, r, http.StatusRequestEntityTooLarge, "file_too_large", "The file is larger than the 2 MB import limit.", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "file_type", "Choose a CSV or Excel file.", nil)
		return
	}
	defer file.Close()
	body, err := recipient.ReadLimited(file, recipient.DefaultLimits().MaxUpload)
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	preview, err := h.svc.Preview(r.Context(), principal.UserID, r.PathValue("id"), RequestID(r.Context()), header.Filename, body)
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *recipientHTTP) batch(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	preview, err := h.svc.Batch(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("batchId"))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (h *recipientHTTP) confirm(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	var body struct {
		AcceptValid bool `json:"acceptValid"`
	}
	if r.ContentLength != 0 {
		if !decodeJSON(w, r, &body) {
			return
		}
	}
	result, err := h.svc.Confirm(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("batchId"), RequestID(r.Context()), body.AcceptValid)
	var blocked *recipient.ConfirmBlocked
	if errors.As(err, &blocked) {
		writeJSON(w, http.StatusConflict, result)
		return
	}
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *recipientHTTP) cancel(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, true)
	if !ok {
		return
	}
	if err := h.svc.Cancel(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("batchId"), RequestID(r.Context())); err != nil {
		writeRecipient(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *recipientHTTP) errors(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.principal(w, r, false)
	if !ok {
		return
	}
	body, err := h.svc.ErrorReport(r.Context(), principal.UserID, r.PathValue("id"), r.PathValue("batchId"))
	if err != nil {
		writeRecipient(w, r, err)
		return
	}
	writeAttachment(w, "text/csv; charset=utf-8", "recipient-import-errors.csv", body)
}

func (h *recipientHTTP) svcMax() int64 { return 2_000_001 }

type recipientBody struct {
	EmployeeID   string `json:"employeeId"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	BudgetGroup  string `json:"budgetGroup"`
	Department   string `json:"department"`
	Active       *bool  `json:"active"`
	BandID       string `json:"bandId"`
	AddressLine1 string `json:"addressLine1"`
	AddressLine2 string `json:"addressLine2"`
	City         string `json:"city"`
	State        string `json:"state"`
	PIN          string `json:"pin"`
}

func (b recipientBody) input() recipient.Input {
	return recipient.Input{
		EmployeeID: b.EmployeeID, Name: b.Name, Email: b.Email, Phone: b.Phone, BudgetGroup: b.BudgetGroup,
		Department: b.Department, Active: b.Active, BandID: b.BandID, AddressLine1: b.AddressLine1,
		AddressLine2: b.AddressLine2, City: b.City, State: b.State, PIN: b.PIN,
	}
}

func writeAttachment(w http.ResponseWriter, contentType, filename string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\""+filename+"\"")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func writeRecipient(w http.ResponseWriter, r *http.Request, err error) {
	var problem *recipient.FileProblem
	if errors.As(err, &problem) {
		status := http.StatusUnprocessableEntity
		if problem.Code == "file_too_large" || problem.Code == "row_limit" {
			status = http.StatusRequestEntityTooLarge
		}
		writeError(w, r, status, problem.Code, problem.Message, nil)
		return
	}
	switch {
	case errors.Is(err, recipient.ErrNeedsChoice):
		writeError(w, r, http.StatusUnprocessableEntity, "import_needs_choice", "Some rows are invalid. Import the valid rows only, or upload a corrected file.", nil)
	case errors.Is(err, recipient.ErrNothingToImport):
		writeError(w, r, http.StatusUnprocessableEntity, "nothing_to_import", "There are no valid rows to import.", nil)
	case errors.Is(err, recipient.ErrExpired):
		writeError(w, r, http.StatusConflict, "import_expired", "This import expired. Upload the file again.", nil)
	case errors.Is(err, recipient.ErrClosed):
		writeError(w, r, http.StatusConflict, "import_closed", "This import is no longer open.", nil)
	default:
		WriteError(w, r, err)
	}
}
