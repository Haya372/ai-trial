package ssoauthorization

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeSSOAuthorizationNotFound         = "SSO_AUTHORIZATION_NOT_FOUND"
	CodeSSOAuthorizationExpired          = "SSO_AUTHORIZATION_EXPIRED"
	CodeSSOAuthorizationProviderMismatch = "SSO_AUTHORIZATION_PROVIDER_MISMATCH"
)

// The messages intentionally omit the state, its hash, the code_verifier and
// the nonce, which must never reach logs (data-handling-guidelines).
var (
	ErrSSOAuthorizationNotFound = domain.NewDomainError(
		CodeSSOAuthorizationNotFound,
		"sso authorization not found",
	)
	ErrSSOAuthorizationExpired = domain.NewDomainError(
		CodeSSOAuthorizationExpired,
		"sso authorization expired",
	)
	ErrSSOAuthorizationProviderMismatch = domain.NewDomainError(
		CodeSSOAuthorizationProviderMismatch,
		"sso authorization provider mismatch",
	)
)
