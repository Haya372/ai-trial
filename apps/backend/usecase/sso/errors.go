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

// Reauth error codes (SPEC-014).
const (
	CodeReauthPasswordSet         = "PASSWORD_SET"
	CodeReauthIdentityMismatch    = "REAUTH_IDENTITY_MISMATCH"
	CodeReauthStale               = "REAUTH_STALE"
	CodeReauthRequiresSession     = "REAUTH_REQUIRES_SESSION"
	CodeReauthSessionUserMismatch = "REAUTH_SESSION_USER_MISMATCH"
	CodeReauthUnauthorized        = "REAUTH_UNAUTHORIZED"
)

var (
	// ErrReauthPasswordSet is returned when a reauth request is for a user
	// who already has a password; they should reauthenticate with password
	// instead (SPEC-014).
	ErrReauthPasswordSet = domain.NewDomainError(CodeReauthPasswordSet, "user has a password")

	// ErrReauthIdentityMismatch is returned when the IdP account returned
	// during reauth does not match the linked identity of the user (SPEC-014).
	ErrReauthIdentityMismatch = domain.NewDomainError(CodeReauthIdentityMismatch, "linked identity mismatch")

	// ErrReauthStale is returned when the IdP's auth_time is missing or
	// predates the authorization request start (SPEC-014).
	ErrReauthStale = domain.NewDomainError(CodeReauthStale, "authentication is stale")

	// ErrReauthRequiresSession is a defensive guard returned when the handler
	// does not set User in the input for a reauth request (SPEC-014).
	ErrReauthRequiresSession = domain.NewDomainError(CodeReauthRequiresSession, "session is required for reauth")

	// ErrReauthSessionUserMismatch is returned when the session user does not
	// match the user recorded in the authorization (SPEC-014).
	ErrReauthSessionUserMismatch = domain.NewDomainError(
		CodeReauthSessionUserMismatch, "session user does not match authorization user")

	// ErrReauthUnauthorized is returned when the session cannot be resolved
	// during the callback reauth flow (SPEC-014).
	ErrReauthUnauthorized = domain.NewDomainError(CodeReauthUnauthorized, "session not found during reauth")
)

const CodeLinkTwoFactorRequired = "TWO_FACTOR_REQUIRED"

// ErrLinkTwoFactorRequired is returned when the account to link has
// two-factor authentication enabled and the code is missing, so the link
// page shows the code input. It is not counted as a failure (SPEC-016).
var ErrLinkTwoFactorRequired = domain.NewDomainError(CodeLinkTwoFactorRequired, "two-factor code is required")
