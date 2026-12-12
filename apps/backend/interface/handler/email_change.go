package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

const (
	metricEmailChangeRequests = "email_change_requests_total"
	opEmailChangeRequest      = "email change request"
)

// RequestEmailChangeExecutor is satisfied by authuc.RequestEmailChangeCommand.
type RequestEmailChangeExecutor interface {
	Execute(ctx context.Context, in authuc.RequestEmailChangeInput) (authuc.RequestEmailChangeOutput, error)
}

type EmailChangeHandler struct {
	request        RequestEmailChangeExecutor
	requestCounter metric.Int64Counter
	logger         *slog.Logger
}

func NewEmailChangeHandler(
	req RequestEmailChangeExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *EmailChangeHandler {
	counter, err := mp.Meter("email_change").Int64Counter(metricEmailChangeRequests,
		metric.WithDescription("Total email change requests"))
	if err != nil {
		otel.Handle(err)
	}
	return &EmailChangeHandler{request: req, requestCounter: counter, logger: logger}
}

// RequestEmailChange handles POST /auth/me/email-change-requests. It does not
// count a 401, like one RequireAuth answers before the handler runs. The new
// address is personal data, so it is never logged.
func (h *EmailChangeHandler) RequestEmailChange(w http.ResponseWriter, r *http.Request) {
	var body api.RequestEmailChangeJSONRequestBody
	u, sess, ok := readSessionRequest(w, r, h.logger, opEmailChangeRequest, &body, h.countRequest)
	if !ok {
		return
	}
	// A missing newEmail never reaches openapi_types.Email's parsing, so it is
	// answered like an unparsable one rather than as INVALID_FORMAT (SPEC-014).
	if body.NewEmail == "" {
		h.countRequest(r.Context(), "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	out, err := h.request.Execute(r.Context(), authuc.RequestEmailChangeInput{
		User: u, Session: sess, NewEmail: string(body.NewEmail),
	})
	if err != nil {
		h.writeRequestError(w, r, u, err)
		return
	}
	h.countRequest(r.Context(), string(out.Outcome))
	w.WriteHeader(http.StatusAccepted)
}

func (h *EmailChangeHandler) writeRequestError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	var ve *domain.ValidationError
	var le *ratelimit.LimitExceededError

	switch {
	case errors.As(err, &ve):
		result := "error_validation"
		if slices.ContainsFunc(ve.Details, func(d domain.ValidationDetail) bool {
			return d.Code == authuc.CodeSameAsCurrentEmail
		}) {
			result = "same_as_current"
		}
		h.countRequest(r.Context(), result)
		writeValidationError(w, ve)

	case errors.Is(err, authuc.ErrReauthRequired):
		h.countRequest(r.Context(), "reauth_required")
		writeReauthRequired(w)

	case errors.As(err, &le):
		h.countRequest(r.Context(), "rate_limited")
		w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(le.RetryAfter)))
		response.WriteError(w, http.StatusTooManyRequests, errCodeTooManyRequests, "Too many requests")

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		writeSignedOut(w, r, h.logger, u, opEmailChangeRequest, err)

	default:
		h.countRequest(r.Context(), "error_internal")
		h.logger.Error("failed to request email change", "error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *EmailChangeHandler) countRequest(ctx context.Context, result string) {
	h.requestCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}
