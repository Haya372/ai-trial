package session

import "github.com/Haya372/ai-trial/backend/domain"

const CodeSessionNotFound = "SESSION_NOT_FOUND"

var ErrSessionNotFound = domain.NewDomainError(CodeSessionNotFound, "session not found")
