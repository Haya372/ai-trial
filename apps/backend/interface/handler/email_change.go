package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

const (
	metricEmailChangeRequests      = "email_change_requests_total"
	metricEmailChangeConfirmations = "email_change_confirmations_total"
	opEmailChangeRequest           = "email change request"

	msgEmailChangeLinkInvalid = "Email change link is invalid or has expired"
	msgEmailTaken             = "Email already registered"
)

// RequestEmailChangeExecutor is satisfied by authuc.RequestEmailChangeCommand.
type RequestEmailChangeExecutor interface {
	Execute(ctx context.Context, in authuc.RequestEmailChangeInput) (authuc.RequestEmailChangeOutput, error)
}

// ConfirmEmailChangeExecutor is satisfied by authuc.ConfirmEmailChangeCommand.
type ConfirmEmailChangeExecutor interface {
	Execute(ctx context.Context, in authuc.ConfirmEmailChangeInput) error
}

type EmailChangeHandler struct {
	request        RequestEmailChangeExecutor
	confirm        ConfirmEmailChangeExecutor
	requestCounter metric.Int64Counter
	confirmCounter metric.Int64Counter
	logger         *slog.Logger
}

func NewEmailChangeHandler(
	req RequestEmailChangeExecutor, c ConfirmEmailChangeExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *EmailChangeHandler {
	meter := mp.Meter("email_change")
	requestCounter, err := meter.Int64Counter(metricEmailChangeRequests,
		metric.WithDescription("Total email change requests"))
	if err != nil {
		otel.Handle(err)
	}
	confirmCounter, err := meter.Int64Counter(metricEmailChangeConfirmations,
		metric.WithDescription("Total email change confirmation attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &EmailChangeHandler{
		request: req, confirm: c, requestCounter: requestCounter, confirmCounter: confirmCounter, logger: logger,
	}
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

// ConfirmEmailChange handles POST /auth/email-change. It needs no session:
// the token alone identifies the account (SPEC-014).
func (h *EmailChangeHandler) ConfirmEmailChange(w http.ResponseWriter, r *http.Request) {
	var body api.ConfirmEmailChangeJSONRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.countConfirm(r.Context(), "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	if err := h.confirm.Execute(r.Context(), authuc.ConfirmEmailChangeInput{Token: body.Token}); err != nil {
		h.writeConfirmError(w, r, err)
		return
	}
	h.countConfirm(r.Context(), "changed")
	w.WriteHeader(http.StatusNoContent)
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
		writeTooManyRequests(w, le)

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

// An unknown, used, replaced or expired link and a deleted account all get
// the same 410, so the response does not tell which of them happened
// (SPEC-014).
func (h *EmailChangeHandler) writeConfirmError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *domain.ValidationError

	switch {
	case errors.As(err, &ve):
		h.countConfirm(r.Context(), "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, emailchangerequest.ErrEmailChangeRequestNotFound),
		errors.Is(err, emailchangerequest.ErrEmailChangeRequestExpired):
		h.countConfirm(r.Context(), "invalid_or_expired")
		response.WriteError(w, http.StatusGone, errCodeGone, msgEmailChangeLinkInvalid)

	// Only the new address's recipient can open the link, so telling them it
	// is taken reveals nothing new (SPEC-014).
	case errors.Is(err, user.ErrEmailTaken):
		h.countConfirm(r.Context(), "email_taken")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgEmailTaken,
			[]response.ErrorDetail{{Code: user.CodeEmailTaken, Message: msgEmailTaken}})

	default:
		h.countConfirm(r.Context(), "error_internal")
		h.logger.Error("failed to confirm email change", "error", err, "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *EmailChangeHandler) countConfirm(ctx context.Context, result string) {
	h.confirmCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}
