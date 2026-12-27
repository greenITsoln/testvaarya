package directory_test

import (
	"context"
	"errors"
	"testing"

	"varyaa/api/internal/directory"
	"varyaa/api/internal/platform"
	"varyaa/api/internal/store"
)

type denyStore struct{}

func (denyStore) RecordCompany(context.Context, store.CompanyChange) (store.Company, error) {
	return store.Company{}, errors.New("should not write")
}

func (denyStore) ListAllCompanies(context.Context) ([]store.Company, error) {
	return nil, errors.New("should not list all")
}

func (denyStore) ListCompaniesForUser(context.Context, string) ([]store.Company, error) {
	return nil, errors.New("should not list memberships")
}

func TestCreateCompanyRequiresPlatformAdmin(t *testing.T) {
	svc := directory.New(denyStore{})
	_, err := svc.CreateCompany(context.Background(), directory.Actor{UserID: "user"}, "Acme", "req")
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("got %v", err)
	}
}

func TestCreateCompanyRejectsBlankNameBeforeWrite(t *testing.T) {
	svc := directory.New(denyStore{})
	_, err := svc.CreateCompany(context.Background(), directory.Actor{PlatformAdmin: true}, "  ", "req")
	var validation *platform.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("got %v", err)
	}
	if validation.FieldErrors()["legalName"] != "required" {
		t.Fatalf("fields %#v", validation.FieldErrors())
	}
}

func TestAnonymousListIsUnauthenticated(t *testing.T) {
	svc := directory.New(denyStore{})
	_, err := svc.ListVisibleCompanies(context.Background(), directory.Actor{})
	if !errors.Is(err, platform.ErrUnauthenticated) {
		t.Fatalf("got %v", err)
	}
}
