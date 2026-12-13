package sso

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeSSOStateMismatch       = "SSO_STATE_MISMATCH"
	CodeSSOEmailUnverified     = "SSO_EMAIL_UNVERIFIED"
	CodeSSOEmailAnotherMethod  = "SSO_EMAIL_ANOTHER_METHOD"
	CodeIdentityProviderFailed = "IDENTITY_PROVIDER_FAILED"
)

// ErrSSOStateMismatch is returned when the cookie state does not match the
// body state, or the cookie is absent (SPEC-012).
var ErrSSOStateMismatch = domain.NewDomainError(CodeSSOStateMismatch, "sso state mismatch")

// ErrSSOEmailUnverified is returned for an unlinked IdP account whose
// email_verified is not true (SPEC-012).
var ErrSSOEmailUnverified = domain.NewDomainError(CodeSSOEmailUnverified, "sso email not verified")

// ErrSSOEmailAnotherMethod is returned when the email matches an account that
// cannot be linked (passwordless, already linked at the same IdP, or multiple
// matches) (SPEC-012).
var ErrSSOEmailAnotherMethod = domain.NewDomainError(CodeSSOEmailAnotherMethod, "email requires another login method")

// ErrIdentityProviderFailed is returned when the IdP call fails or its
// response cannot be used. The underlying cause is wrapped for logs and must
// never include the code, state, nonce, verifier or tokens (SPEC-012).
var ErrIdentityProviderFailed = domain.NewDomainError(CodeIdentityProviderFailed, "identity provider failed")

const CodeLinkAccountLocked = "SSO_LINK_ACCOUNT_LOCKED"

// ErrLinkAccountLocked is returned when a link confirmation is attempted while
// the account is locked. Its HTTP mapping (401 UNAUTHORIZED) intentionally
// matches ErrPasswordMismatch so callers cannot tell the two apart (SPEC-012).
var ErrLinkAccountLocked = domain.NewDomainError(CodeLinkAccountLocked, "account is locked")

const CodePasswordRequired = "PASSWORD_REQUIRED"

// ErrPasswordRequired refuses to unlink an IdP from an account without a
// password, which would leave it no way to sign in. The screen normally does
// not send such a request; this guards a direct API call (SPEC-014).
var ErrPasswordRequired = domain.NewDomainError(CodePasswordRequired, "password required to unlink identity")
