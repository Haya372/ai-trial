package handler

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

// domainErrorResponse is the HTTP status/code/message a domain error code
// maps to.
type domainErrorResponse struct {
	status  int
	code    string
	message string
}

// msgResourceNotFound is the shared 404 message for every "not found" domain
// error mapping, so handlers don't each restate the same literal.
const msgResourceNotFound = "Resource not found"

// errCodeTooManyRequests is the error code for 429 responses (ADR-013).
const errCodeTooManyRequests = "TOO_MANY_REQUESTS"

// retryAfterSeconds converts d to whole seconds, rounded up, with a minimum
// of 1 (ADR-045, decision 6).
func retryAfterSeconds(d time.Duration) int {
	secs := math.Ceil(d.Seconds())
	if secs < 1 {
		return 1
	}
	return int(secs)
}

// writeDomainError maps a *domain.ValidationError to a 400 with field
// details, a *ratelimit.LimitExceededError to 429 with Retry-After, and a
// *domain.DomainError to whatever mapping registers for its Code(); anything
// else, including an unmapped domain error code, is logged and reported as a
// 500. Shared by every handler's usecase-error translation so a new domain
// error code needs updating in exactly one mapping.
func writeDomainError(
	w http.ResponseWriter, r *http.Request, logger *slog.Logger, err error, mapping map[string]domainErrorResponse,
) {
	var ve *domain.ValidationError
	var de *domain.DomainError
	var le *ratelimit.LimitExceededError

	switch {
	case errors.As(err, &ve):
		writeValidationError(w, ve)
	case errors.As(err, &le):
		writeTooManyRequests(w, le)
	case errors.As(err, &de):
		if m, ok := mapping[de.Code()]; ok {
			response.WriteError(w, m.status, m.code, m.message)
			return
		}
		logger.Error("unexpected domain error", "error", err, "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	default:
		logger.Error("internal error", "error", err, "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writeTooManyRequests answers a reached rate limit with Retry-After
// (ADR-045, decision 6).
func writeTooManyRequests(w http.ResponseWriter, le *ratelimit.LimitExceededError) {
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(le.RetryAfter)))
	response.WriteError(w, http.StatusTooManyRequests, errCodeTooManyRequests, "Too many requests")
}

// writeValidationError answers a *domain.ValidationError with its details (ADR-013).
func writeValidationError(w http.ResponseWriter, ve *domain.ValidationError) {
	details := make([]response.ErrorDetail, len(ve.Details))
	for i, d := range ve.Details {
		details[i] = response.ErrorDetail{Field: d.Field, Code: d.Code, Message: d.Message}
	}
	response.WriteValidationError(w, details)
}
