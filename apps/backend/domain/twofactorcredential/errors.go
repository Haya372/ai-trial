package twofactorcredential

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeTwoFactorNotEnabled     = "TWO_FACTOR_NOT_ENABLED"
	CodeTwoFactorAlreadyEnabled = "TWO_FACTOR_ALREADY_ENABLED"
	CodeTotpCodeMismatch        = "TOTP_CODE_MISMATCH"
	CodeRecoveryCodeMismatch    = "RECOVERY_CODE_MISMATCH"
)

// The messages never include the submitted code (data-handling-guidelines).
var (
	ErrTwoFactorNotEnabled = domain.NewDomainError(
		CodeTwoFactorNotEnabled,
		"two-factor authentication is not enabled",
	)
	ErrTwoFactorAlreadyEnabled = domain.NewDomainError(
		CodeTwoFactorAlreadyEnabled,
		"two-factor authentication is already enabled",
	)
	ErrTotpCodeMismatch = domain.NewDomainError(
		CodeTotpCodeMismatch,
		"authenticator code does not match",
	)
	ErrRecoveryCodeMismatch = domain.NewDomainError(
		CodeRecoveryCodeMismatch,
		"recovery code does not match",
	)
)
