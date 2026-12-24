package freebusylink

import "github.com/Haya372/ai-trial/backend/domain"

const CodeLocalDateInvalid = "INVALID_FORMAT"

var ErrLocalDateInvalid = domain.NewDomainError(CodeLocalDateInvalid, "Date does not exist in the calendar")
