package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"varyaa/api/internal/auth"
	"varyaa/api/internal/campaign"
	"varyaa/api/internal/catalogue"
	"varyaa/api/internal/company"
	"varyaa/api/internal/finance"
	"varyaa/api/internal/participation"
	"varyaa/api/internal/payment"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/recipient"
	"varyaa/api/internal/reporting"
	"varyaa/api/internal/selection"
	"varyaa/api/internal/support"
)

const DefaultAddr = ":8080"

// Pinger reports whether the database is reachable.
type Pinger interface {
	Ping(context.Context) error
}

// ServerDeps configures the HTTP server. A nil DB fails readiness and does not fail liveness.
type ServerDeps struct {
	Addr           string
	WebOrigin      string
	BrowserOrigins BrowserOrigins
	DB             Pinger
	Logger         *slog.Logger
	BodyLimit      int64
	RequestTimeout time.Duration
	ReadyTimeout   time.Duration
	Limiter        *Limiter
	Clock          func() time.Time
	Auth           *auth.Service
	Company        *company.Service
	Catalogue      *catalogue.Service
	Recipients     *recipient.Service
	Campaigns      *campaign.Service
	Finance        *finance.Service
	Payments       *payment.Service
	Participation  *participation.Service
	Selection      *selection.Service
	Reporting      *reporting.Service
	Support        *support.Service
	SecureCookies  bool
}

type application struct {
	deps ServerDeps
}

// NewServer returns an HTTP server with probes, versioned routes, and safe errors.
func NewServer(deps ServerDeps) *http.Server {
	if deps.Addr == "" {
		deps.Addr = DefaultAddr
	}
	if deps.Logger == nil {
		deps.Logger = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if deps.BodyLimit == 0 {
		deps.BodyLimit = 4 << 20
	}
	if deps.RequestTimeout == 0 {
		deps.RequestTimeout = 15 * time.Second
	}
	if deps.ReadyTimeout == 0 {
		deps.ReadyTimeout = 2 * time.Second
	}
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	app := &application{deps: deps}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", app.livez)
	mux.HandleFunc("GET /readyz", app.readyz)
	mux.HandleFunc("GET /api/v1/status", app.status)
	mux.HandleFunc("POST /api/v1/companies", app.companies)
	origins := deps.BrowserOrigins
	if len(origins.List()) == 0 && deps.WebOrigin != "" {
		origins = NewBrowserOrigins([]string{deps.WebOrigin})
	}
	if deps.Auth != nil {
		registerAuth(mux, deps.Auth, origins, deps.SecureCookies)
	}
	if deps.Company != nil && deps.Auth != nil {
		registerCompany(mux, deps.Auth, deps.Company, origins)
	}
	if deps.Catalogue != nil && deps.Auth != nil {
		registerCatalogue(mux, deps.Auth, deps.Catalogue, origins)
	}
	if deps.Recipients != nil && deps.Auth != nil {
		registerRecipients(mux, deps.Auth, deps.Recipients, origins)
	}
	if deps.Campaigns != nil && deps.Auth != nil {
		registerCampaigns(mux, deps.Auth, deps.Campaigns, origins)
	}
	if deps.Finance != nil && deps.Auth != nil {
		registerFinance(mux, deps.Auth, deps.Finance, deps.Participation, origins)
	}
	if deps.Payments != nil && deps.Auth != nil {
		registerPayment(mux, deps.Auth, deps.Payments, origins)
	}
	if deps.Participation != nil && deps.Auth != nil {
		registerParticipation(mux, deps.Auth, deps.Participation, origins)
	}
	if deps.Selection != nil && deps.Auth != nil {
		registerSelection(mux, deps.Auth, deps.Selection, origins, deps.WebOrigin)
	}
	if deps.Reporting != nil && deps.Auth != nil {
		registerReporting(mux, deps.Auth, deps.Reporting, origins)
	}
	if deps.Support != nil && deps.Auth != nil {
		registerSupport(mux, deps.Auth, deps.Support, origins)
	}
	mux.HandleFunc("/api/v1/", app.unavailable)
	handler := chain(deps.Logger, origins, deps.Limiter, deps.BodyLimit, deps.RequestTimeout, mux)
	return &http.Server{
		Addr:              deps.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func (a *application) livez(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (a *application) readyz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if a.deps.DB == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("unavailable"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), a.deps.ReadyTimeout)
	defer cancel()
	if err := a.deps.DB.Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("unavailable"))
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

func (a *application) status(w http.ResponseWriter, _ *http.Request) {
	presented := platform.Business(a.deps.Clock().UTC()).Format(time.RFC3339)
	writeJSON(w, http.StatusOK, map[string]string{"service": "varyaa", "presentedAt": presented})
}

func (a *application) companies(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil || !json.Valid(body) {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
		return
	}
	writeError(w, r, http.StatusUnauthorized, "unauthenticated", "Authentication is required", nil)
}

func (a *application) unavailable(w http.ResponseWriter, r *http.Request) {
	writeError(w, r, http.StatusNotFound, "not_found", "Resource unavailable", nil)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, fields map[string]string) {
	errBody := map[string]any{
		"code":      code,
		"message":   message,
		"requestId": RequestID(r.Context()),
	}
	if len(fields) > 0 {
		errBody["fields"] = fields
	}
	writeJSON(w, status, map[string]any{"error": errBody})
}

// WriteError maps a domain error to a safe JSON response.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *platform.ValidationError
	if errors.As(err, &validation) {
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "Check the submitted fields", validation.FieldErrors())
		return
	}
	switch {
	case errors.Is(err, platform.ErrInvalid):
		writeError(w, r, http.StatusBadRequest, "invalid_request", "Invalid request", nil)
	case errors.Is(err, platform.ErrUnauthenticated):
		writeError(w, r, http.StatusUnauthorized, "unauthenticated", "Authentication is required", nil)
	case errors.Is(err, platform.ErrForbidden):
		writeError(w, r, http.StatusForbidden, "forbidden", "Forbidden", nil)
	case errors.Is(err, platform.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "Resource unavailable", nil)
	case errors.Is(err, platform.ErrConflict):
		writeError(w, r, http.StatusConflict, "conflict", "Conflict", nil)
	case errors.Is(err, platform.ErrRateLimited):
		writeError(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests", nil)
	default:
		writeError(w, r, http.StatusInternalServerError, "internal", "Something went wrong", nil)
	}
}

// ShutdownGracefully shuts down the server within the given context.
func ShutdownGracefully(ctx context.Context, srv *http.Server) error {
	return srv.Shutdown(ctx)
}
