package useridentity

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeUserIdentityNotFound  = "USER_IDENTITY_NOT_FOUND"
	CodeIdentityAlreadyLinked = "IDENTITY_ALREADY_LINKED"
)

var (
	ErrUserIdentityNotFound  = domain.NewDomainError(CodeUserIdentityNotFound, "user identity not found")
	ErrIdentityAlreadyLinked = domain.NewDomainError(CodeIdentityAlreadyLinked, "identity already linked")
)
