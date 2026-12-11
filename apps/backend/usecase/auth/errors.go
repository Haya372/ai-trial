package auth

import "github.com/Haya372/ai-trial/backend/domain"

const CodeReauthenticationLocked = "REAUTHENTICATION_LOCKED"

// ErrReauthenticationLocked is separate from user.ErrPasswordMismatch only
// for the metric: the response must not tell the two apart (SPEC-014).
var ErrReauthenticationLocked = domain.NewDomainError(CodeReauthenticationLocked, "account is locked")
