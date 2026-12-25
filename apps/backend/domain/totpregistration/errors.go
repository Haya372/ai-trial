package totpregistration

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeTotpRegistrationNotFound        = "TOTP_REGISTRATION_NOT_FOUND"
	CodeTotpRegistrationExpired         = "TOTP_REGISTRATION_EXPIRED"
	CodeTotpRegistrationSessionMismatch = "TOTP_REGISTRATION_SESSION_MISMATCH"
)

// A wrong code is twofactorcredential.ErrTotpCodeMismatch, shared with
// sign-in. The messages never include the secret (data-handling-guidelines).
var (
	ErrTotpRegistrationNotFound = domain.NewDomainError(
		CodeTotpRegistrationNotFound,
		"TOTP registration not found",
	)
	ErrTotpRegistrationExpired = domain.NewDomainError(
		CodeTotpRegistrationExpired,
		"TOTP registration expired",
	)
	ErrTotpRegistrationSessionMismatch = domain.NewDomainError(
		CodeTotpRegistrationSessionMismatch,
		"TOTP registration was started by another session",
	)
)
