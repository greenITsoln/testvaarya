package directory

import (
	"context"
	"strings"

	"varyaa/api/internal/platform"
	"varyaa/api/internal/store"
)

// Actor is the server-resolved caller. Company identity is never taken from caller input alone.
type Actor struct {
	UserID        string
	PlatformAdmin bool
}

// CompanyStore is the persistence surface used by the directory.
type CompanyStore interface {
	RecordCompany(ctx context.Context, change store.CompanyChange) (store.Company, error)
	ListAllCompanies(ctx context.Context) ([]store.Company, error)
	ListCompaniesForUser(ctx context.Context, userID string) ([]store.Company, error)
}

// IdentityLookup is the Phase 06 user lookup. It does not authenticate a request.
type IdentityLookup interface {
	FindUserByEmail(ctx context.Context, email string) (store.User, error)
}

// Service applies tenant and platform-admin rules before repository calls.
type Service struct {
	companies CompanyStore
}

func New(companies CompanyStore) *Service { return &Service{companies: companies} }

// Store already implements the Phase 06 lookup. Authentication itself is not implemented here.
var _ IdentityLookup = (*store.Store)(nil)

func (s *Service) CreateCompany(ctx context.Context, actor Actor, legalName, requestID string) (store.Company, error) {
	if !actor.PlatformAdmin {
		return store.Company{}, platform.ErrForbidden
	}
	legalName = strings.TrimSpace(legalName)
	if legalName == "" {
		return store.Company{}, &platform.ValidationError{Fields: map[string]string{"legalName": "required"}}
	}
	return s.companies.RecordCompany(ctx, store.CompanyChange{
		ActorUserID: actor.UserID,
		LegalName:   legalName,
		DisplayName: legalName,
		RequestID:   requestID,
	})
}

func (s *Service) ListVisibleCompanies(ctx context.Context, actor Actor) ([]store.Company, error) {
	if actor.PlatformAdmin {
		return s.companies.ListAllCompanies(ctx)
	}
	if actor.UserID == "" {
		return nil, platform.ErrUnauthenticated
	}
	return s.companies.ListCompaniesForUser(ctx, actor.UserID)
}
