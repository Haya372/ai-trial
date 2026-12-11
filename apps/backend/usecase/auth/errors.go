package auth

import "github.com/Haya372/ai-trial/backend/domain"

const CodeAccountLocked = "ACCOUNT_LOCKED"

// ErrAccountLocked is separate from user.ErrPasswordMismatch only
// for the metric: the response must not tell the two apart (SPEC-014).
var ErrAccountLocked = domain.NewDomainError(CodeAccountLocked, "account is locked")
