package sso

import "github.com/Haya372/ai-trial/backend/domain"

const CodeLinkAccountLocked = "SSO_LINK_ACCOUNT_LOCKED"

// ErrLinkAccountLocked is returned when a link confirmation is attempted while
// the account is locked. Its HTTP mapping (401 UNAUTHORIZED) intentionally
// matches ErrPasswordMismatch so callers cannot tell the two apart (SPEC-012).
var ErrLinkAccountLocked = domain.NewDomainError(CodeLinkAccountLocked, "account is locked")
