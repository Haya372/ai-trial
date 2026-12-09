package emailchangerequest

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeEmailChangeRequestNotFound = "EMAIL_CHANGE_REQUEST_NOT_FOUND"
	CodeEmailChangeRequestExpired  = "EMAIL_CHANGE_REQUEST_EXPIRED"
)

// The messages intentionally omit the token, its hash and the new address,
// which must never reach logs (data-handling-guidelines).
var (
	ErrEmailChangeRequestNotFound = domain.NewDomainError(
		CodeEmailChangeRequestNotFound, "email change request not found",
	)
	ErrEmailChangeRequestExpired = domain.NewDomainError(
		CodeEmailChangeRequestExpired, "email change request expired",
	)
)
