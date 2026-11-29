package passwordresettoken

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodePasswordResetTokenNotFound = "PASSWORD_RESET_TOKEN_NOT_FOUND"
	CodePasswordResetTokenExpired  = "PASSWORD_RESET_TOKEN_EXPIRED"
)

// The messages intentionally omit the token and its hash, which must never
// reach logs (data-handling-guidelines).
var (
	ErrPasswordResetTokenNotFound = domain.NewDomainError(CodePasswordResetTokenNotFound, "password reset token not found")
	ErrPasswordResetTokenExpired  = domain.NewDomainError(CodePasswordResetTokenExpired, "password reset token expired")
)
