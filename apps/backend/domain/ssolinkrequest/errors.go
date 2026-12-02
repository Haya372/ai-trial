package ssolinkrequest

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeSSOLinkRequestNotFound = "SSO_LINK_REQUEST_NOT_FOUND"
	CodeSSOLinkRequestExpired  = "SSO_LINK_REQUEST_EXPIRED"
)

// The messages intentionally omit the token and its hash, which must never
// reach logs (data-handling-guidelines).
var (
	ErrSSOLinkRequestNotFound = domain.NewDomainError(CodeSSOLinkRequestNotFound, "sso link request not found")
	ErrSSOLinkRequestExpired  = domain.NewDomainError(CodeSSOLinkRequestExpired, "sso link request expired")
)
