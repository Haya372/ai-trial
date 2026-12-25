package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricTwoFactorDisablements = "two_factor_disablements_total"
	labelSecondFactor           = "second_factor"

	codePasswordOrCodeMismatch = "PASSWORD_OR_CODE_MISMATCH"
	msgPasswordOrCodeIncorrect = "Password or code is incorrect"
	msgTwoFactorNotEnabled     = "Two-factor authentication is not enabled"

	opTwoFactorDisable = "two-factor disable"
)

// DisableTwoFactorExecutor is satisfied by authuc.DisableTwoFactorCommand.
type DisableTwoFactorExecutor interface {
	Execute(ctx context.Context, in authuc.DisableTwoFactorInput) (authuc.SecondFactor, error)
}

type TwoFactorHandler struct {
	disable             DisableTwoFactorExecutor
	disablementsCounter metric.Int64Counter
	logger              *slog.Logger
}

func NewTwoFactorHandler(d DisableTwoFactorExecutor, mp metric.MeterProvider, logger *slog.Logger) *TwoFactorHandler {
	counter, err := mp.Meter("twofactor").Int64Counter(metricTwoFactorDisablements,
		metric.WithDescription("Total two-factor authentication disablement attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &TwoFactorHandler{disable: d, disablementsCounter: counter, logger: logger}
}

// DisableTwoFactor handles DELETE /auth/me/two-factor-authentication. A 401
// that RequireAuth answers before the handler runs is not counted.
func (h *TwoFactorHandler) DisableTwoFactor(w http.ResponseWriter, r *http.Request) {
	var body api.DisableTwoFactorAuthenticationJSONRequestBody
	u, sess, ok := readSessionRequest(w, r, h.logger, opTwoFactorDisable, &body,
		func(ctx context.Context, result string) { h.countDisable(ctx, result, authuc.SecondFactorUnknown) })
	if !ok {
		return
	}
	var code string
	if body.Code != nil {
		code = *body.Code
	}

	factor, err := h.disable.Execute(r.Context(), authuc.DisableTwoFactorInput{
		User: u, Session: sess, Password: body.Password, Code: code,
	})
	if err != nil {
		h.writeDisableError(w, r, u, err)
		return
	}
	h.countDisable(r.Context(), "disabled", factor)
	w.WriteHeader(http.StatusNoContent)
}

func (h *TwoFactorHandler) writeDisableError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	ctx := r.Context()
	ve, isValidation := errors.AsType[*domain.ValidationError](err)

	switch {
	case isValidation:
		h.countDisable(ctx, "error_validation", authuc.SecondFactorUnknown)
		writeValidationError(w, ve)

	case errors.Is(err, user.ErrPasswordMismatch),
		errors.Is(err, authuc.ErrAccountLocked),
		errors.Is(err, twofactorcredential.ErrTotpCodeMismatch),
		errors.Is(err, twofactorcredential.ErrRecoveryCodeMismatch):
		h.countDisable(ctx, "password_or_code_mismatch", authuc.SecondFactorUnknown)
		var reason string
		if de, ok := errors.AsType[*domain.DomainError](err); ok {
			reason = de.Code()
		}
		h.logger.Warn("two-factor disable failed", "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
		// One answer for all of them, so the response tells neither which
		// input was wrong nor that the account is locked (SPEC-016).
		response.WriteValidationError(w, []response.ErrorDetail{{
			Field: "password", Code: codePasswordOrCodeMismatch, Message: msgPasswordOrCodeIncorrect,
		}})

	case errors.Is(err, twofactorcredential.ErrTwoFactorNotEnabled):
		h.countDisable(ctx, "conflict_not_enabled", authuc.SecondFactorUnknown)
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorNotEnabled,
			[]response.ErrorDetail{{Code: twofactorcredential.CodeTwoFactorNotEnabled, Message: msgTwoFactorNotEnabled}})

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		h.countDisable(ctx, "unauthorized", authuc.SecondFactorUnknown)
		writeSignedOut(w, r, h.logger, u, opTwoFactorDisable, err)

	default:
		h.countDisable(ctx, "error_internal", authuc.SecondFactorUnknown)
		h.logger.Error("failed to disable two-factor authentication",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *TwoFactorHandler) countDisable(ctx context.Context, result string, factor authuc.SecondFactor) {
	h.disablementsCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(labelResult, result), attribute.String(labelSecondFactor, string(factor)),
	))
}
