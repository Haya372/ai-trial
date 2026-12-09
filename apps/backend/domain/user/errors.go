package user

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeUserNotFound       = "USER_NOT_FOUND"
	CodeEmailTaken         = "EMAIL_TAKEN"
	CodePasswordMismatch   = "PASSWORD_MISMATCH"
	CodePasswordNotSet     = "PASSWORD_NOT_SET"
	CodePasswordAlreadySet = "PASSWORD_ALREADY_SET"
)

var (
	ErrUserNotFound       = domain.NewDomainError(CodeUserNotFound, "user not found")
	ErrEmailTaken         = domain.NewDomainError(CodeEmailTaken, "email already registered")
	ErrPasswordMismatch   = domain.NewDomainError(CodePasswordMismatch, "password does not match")
	ErrPasswordNotSet     = domain.NewDomainError(CodePasswordNotSet, "account has no password to change")
	ErrPasswordAlreadySet = domain.NewDomainError(CodePasswordAlreadySet, "account already has a password")
)
