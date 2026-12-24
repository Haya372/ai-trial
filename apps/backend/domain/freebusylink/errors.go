package freebusylink

import "github.com/Haya372/ai-trial/backend/domain"

// CodeLocalDateInvalid doubles as details[].code of the period validation
// error (SPEC-015 POST /free-busy-links).
const CodeLocalDateInvalid = "INVALID_FORMAT"

var ErrLocalDateInvalid = domain.NewDomainError(CodeLocalDateInvalid, "Date does not exist in the calendar")
