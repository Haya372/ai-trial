// Package sso holds the use cases for signing in with an external IdP
// (SPEC-012).
package sso

//go:generate go tool mockgen -destination=generated/identity_provider.go -package=mock github.com/Haya372/ai-trial/backend/usecase/sso IdentityProvider

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
)

const CodeUnknownIdentityProvider = "UNKNOWN_IDENTITY_PROVIDER"

// idpTimeout bounds the IdP traffic of one request, both when building the
// authorization URL and when exchanging the code (SPEC-012).
const idpTimeout = 2 * time.Second

// ErrUnknownIdentityProvider means no IdentityProvider is registered for the
// requested provider. It is a DomainError so handlers can map it to the 400
// that SPEC-012 requires.
var ErrUnknownIdentityProvider = domain.NewDomainError(CodeUnknownIdentityProvider, "unknown identity provider")

// IdPClaims is what the use cases need from a verified ID token, independent
// of the IdP (ADR-043).
type IdPClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	// AuthTime is when the user authenticated at the IdP (the auth_time
	// claim), or nil when the ID token does not have it.
	AuthTime *time.Time
}

// AuthorizationURLOptions changes what the authorization URL asks of the IdP.
// The zero value is the URL for signing in (SPEC-012).
type AuthorizationURLOptions struct {
	// RequireFreshLogin adds prompt=login and max_age=0, asking the IdP to
	// authenticate the user again (SPEC-014). The IdP may not comply, so
	// callers must check IdPClaims.AuthTime.
	RequireFreshLogin bool
}

// IdentityProvider hides the differences between IdPs so that the use cases
// never branch on the provider (ADR-043). An error from either method means
// the IdP side failed. Implementations must keep the code, state, nonce,
// code_verifier and tokens out of the error messages, which may be logged.
type IdentityProvider interface {
	// BuildAuthorizationURL returns the IdP's authorization endpoint URL for
	// the request. It derives the S256 code_challenge from codeVerifier.
	BuildAuthorizationURL(
		ctx context.Context, state ssoauthorization.State, nonce, codeVerifier string, opts AuthorizationURLOptions,
	) (string, error)
	// ExchangeCode exchanges code at the token endpoint and returns the claims
	// of the ID token only after verifying its signature, iss, aud, exp and
	// that its nonce equals expectedNonce.
	ExchangeCode(ctx context.Context, code, codeVerifier, expectedNonce string) (IdPClaims, error)
}

// IdentityProviderRegistry looks up the IdentityProvider for a provider.
type IdentityProviderRegistry struct {
	providers map[string]IdentityProvider
}

func NewIdentityProviderRegistry(providers map[string]IdentityProvider) *IdentityProviderRegistry {
	return &IdentityProviderRegistry{providers: maps.Clone(providers)}
}

// Get returns ErrUnknownIdentityProvider for a provider that is not
// registered, so only registered values are ever written to the database
// (SPEC-012).
func (r *IdentityProviderRegistry) Get(provider string) (IdentityProvider, error) {
	p, ok := r.providers[provider]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownIdentityProvider, provider)
	}
	return p, nil
}

// Has reports whether provider is registered. The handler uses it to
// normalise the provider label in metrics so arbitrary path values do not
// inflate cardinality (SPEC-012).
func (r *IdentityProviderRegistry) Has(provider string) bool {
	_, ok := r.providers[provider]
	return ok
}
