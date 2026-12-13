package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricEmailChangeConfirmations = "email_change_confirmations_total"

	msgEmailChangeLinkInvalid = "Email change link is invalid or has expired"
	msgEmailTaken             = "Email already registered"
)

// ConfirmEmailChangeExecutor is satisfied by authuc.ConfirmEmailChangeCommand.
type ConfirmEmailChangeExecutor interface {
	Execute(ctx context.Context, in authuc.ConfirmEmailChangeInput) error
}

type EmailChangeHandler struct {
	confirm        ConfirmEmailChangeExecutor
	confirmCounter metric.Int64Counter
	logger         *slog.Logger
}

func NewEmailChangeHandler(
	c ConfirmEmailChangeExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *EmailChangeHandler {
	confirmCounter, err := mp.Meter("email_change").Int64Counter(metricEmailChangeConfirmations,
		metric.WithDescription("Total email change confirmation attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &EmailChangeHandler{confirm: c, confirmCounter: confirmCounter, logger: logger}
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
