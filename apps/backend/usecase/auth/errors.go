package auth

import "github.com/Haya372/ai-trial/backend/domain"

const CodeAccountLocked = "ACCOUNT_LOCKED"

// ErrAccountLocked is separate from user.ErrPasswordMismatch only
// for the metric: the response must not tell the two apart (SPEC-014).
var ErrAccountLocked = domain.NewDomainError(CodeAccountLocked, "account is locked")

const CodeReauthRequired = "REAUTH_REQUIRED"

// ErrReauthRequired rejects an operation whose session is not reauthenticated
// or whose reauthentication expired. The server judges it, whatever the screen
// showed (SPEC-014).
var ErrReauthRequired = domain.NewDomainError(CodeReauthRequired, "reauthentication required")

// CodePasswordOrCodeMismatch is shared by every operation that rejects a wrong
// password, a wrong TOTP code, or a locked account with the same 400 body, so
// the response does not reveal which check failed (SPEC-016).
const CodePasswordOrCodeMismatch = "PASSWORD_OR_CODE_MISMATCH"
