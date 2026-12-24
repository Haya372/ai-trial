package twofactorchallenge

import "github.com/Haya372/ai-trial/backend/domain"

const (
	CodeTwoFactorChallengeNotFound = "TWO_FACTOR_CHALLENGE_NOT_FOUND"
	CodeTwoFactorChallengeExpired  = "TWO_FACTOR_CHALLENGE_EXPIRED"
)

// The messages never include the token or its hash (data-handling-guidelines).
var (
	ErrTwoFactorChallengeNotFound = domain.NewDomainError(
		CodeTwoFactorChallengeNotFound,
		"two-factor challenge not found",
	)
	ErrTwoFactorChallengeExpired = domain.NewDomainError(
		CodeTwoFactorChallengeExpired,
		"two-factor challenge expired",
	)
)
