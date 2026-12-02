package sso_test

import (
	"errors"
	"testing"

	"go.uber.org/mock/gomock"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
	mock "github.com/Haya372/ai-trial/backend/usecase/sso/generated"
)

const testProvider = "mock"

func TestIdentityProviderRegistry_Get_returnsRegisteredProvider(t *testing.T) {
	ctrl := gomock.NewController(t)
	idp := mock.NewMockIdentityProvider(ctrl)
	registry := sso.NewIdentityProviderRegistry(map[string]sso.IdentityProvider{testProvider: idp})

	got, err := registry.Get(testProvider)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != idp {
		t.Errorf("Get() = %v, want the registered provider", got)
	}
}

func TestIdentityProviderRegistry_Get_rejectsUnknownProvider(t *testing.T) {
	ctrl := gomock.NewController(t)
	registry := sso.NewIdentityProviderRegistry(map[string]sso.IdentityProvider{
		testProvider: mock.NewMockIdentityProvider(ctrl),
	})

	_, err := registry.Get("other")
	if !errors.Is(err, sso.ErrUnknownIdentityProvider) {
		t.Errorf("Get() error = %v, want %v", err, sso.ErrUnknownIdentityProvider)
	}
	// Handlers map errors to HTTP statuses by DomainError code, and SPEC-012
	// needs a 400 for an unregistered provider rather than the 500 fallback.
	var de *domain.DomainError
	if !errors.As(err, &de) {
		t.Fatalf("Get() error %v is not a *domain.DomainError", err)
	}
	if de.Code() != "UNKNOWN_IDENTITY_PROVIDER" {
		t.Errorf("Code() = %q, want %q", de.Code(), "UNKNOWN_IDENTITY_PROVIDER")
	}
}

func TestNewIdentityProviderRegistry_copiesTheGivenMap(t *testing.T) {
	ctrl := gomock.NewController(t)
	providers := map[string]sso.IdentityProvider{testProvider: mock.NewMockIdentityProvider(ctrl)}
	registry := sso.NewIdentityProviderRegistry(providers)

	delete(providers, testProvider)

	if _, err := registry.Get(testProvider); err != nil {
		t.Errorf("Get() error = %v after the caller changed its map, want nil", err)
	}
}
