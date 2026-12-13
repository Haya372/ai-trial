package useridentity

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeUserIdentityNotFound  = "USER_IDENTITY_NOT_FOUND"
	CodeIdentityAlreadyLinked = "IDENTITY_ALREADY_LINKED"
	CodePasswordRequired      = "PASSWORD_REQUIRED"
)

var (
	ErrUserIdentityNotFound  = domain.NewDomainError(CodeUserIdentityNotFound, "user identity not found")
	ErrIdentityAlreadyLinked = domain.NewDomainError(CodeIdentityAlreadyLinked, "identity already linked")
	// ErrPasswordRequiredForUnlink refuses to unlink an IdP from an account
	// without a password, which would leave it no way to sign in. The screen
	// normally does not send such a request; this guards a direct API call
	// (SPEC-014).
	ErrPasswordRequiredForUnlink = domain.NewDomainError(CodePasswordRequired, "password required to unlink identity")
)
