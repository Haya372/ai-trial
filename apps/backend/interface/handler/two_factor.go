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
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricTwoFactorRecoveryCodeReissuances = "two_factor_recovery_code_reissuances_total"
	msgTwoFactorNotEnabled                 = "Two-factor authentication is not enabled"
)

// ReissueRecoveryCodesExecutor is satisfied by authuc.ReissueRecoveryCodesCommand.
type ReissueRecoveryCodesExecutor interface {
	Execute(ctx context.Context, in authuc.ReissueRecoveryCodesInput) (authuc.ReissueRecoveryCodesOutput, error)
}

// TwoFactorHandler handles two-factor authentication operations. Methods for
// enabling two-factor (issue #689 et al.) will be added here.
type TwoFactorHandler struct {
	reissue             ReissueRecoveryCodesExecutor
	disable             DisableTwoFactorExecutor
	reissueCounter      metric.Int64Counter
	disablementsCounter metric.Int64Counter
	logger              *slog.Logger
}

func NewTwoFactorHandler(
	reissue ReissueRecoveryCodesExecutor,
	disable DisableTwoFactorExecutor,
	mp metric.MeterProvider,
	logger *slog.Logger,
) *TwoFactorHandler {
	meter := mp.Meter("two_factor")
	reissueCounter, err := meter.Int64Counter(
		metricTwoFactorRecoveryCodeReissuances,
		metric.WithDescription("Total recovery code reissuance attempts"),
	)
	if err != nil {
		otel.Handle(err)
	}
	disablementsCounter, err := meter.Int64Counter(
		metricTwoFactorDisablements,
		metric.WithDescription("Total two-factor authentication disablement attempts"),
	)
	if err != nil {
		otel.Handle(err)
	}
	return &TwoFactorHandler{
		reissue: reissue, disable: disable,
		reissueCounter: reissueCounter, disablementsCounter: disablementsCounter, logger: logger,
	}
}

// ReissueRecoveryCodes handles POST /auth/me/two-factor-authentication/recovery-codes.
// It does not count a 401 from RequireAuth, which runs before the handler.
func (h *TwoFactorHandler) ReissueRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	var body api.ReissueRecoveryCodesJSONRequestBody
	u, _, ok := readSessionRequest(w, r, h.logger, "recovery code reissue", &body, h.countReissue)
	if !ok {
		return
	}

	out, err := h.reissue.Execute(r.Context(), authuc.ReissueRecoveryCodesInput{
		User:     u,
		Password: body.Password,
		Code:     body.Code,
	})
	if err != nil {
		h.writeReissueError(w, r, u, err)
		return
	}

	codes := make([]string, len(out.RecoveryCodes))
	for i, p := range out.RecoveryCodes {
		codes[i] = p.Display()
	}
	h.countReissue(r.Context(), "reissued")
	resp, err := json.Marshal(api.RecoveryCodesResponse{RecoveryCodes: codes})
	if err != nil {
		h.countReissue(r.Context(), "error_internal")
		h.logger.Error("failed to marshal recovery codes response",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(resp)
}

func (h *TwoFactorHandler) writeReissueError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	var ve *domain.ValidationError

	switch {
	case errors.As(err, &ve):
		h.countReissue(r.Context(), "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, user.ErrPasswordMismatch),
		errors.Is(err, tfc.ErrTotpCodeMismatch),
		errors.Is(err, authuc.ErrAccountLocked):
		h.countReissue(r.Context(), "password_or_code_mismatch")
		h.logger.Warn("recovery code reissue failed",
			"user_id", u.ID(), "reason", reissueFailureReason(err), "path", route.Pattern(r))
		response.WriteValidationError(w, []response.ErrorDetail{{
			Field:   "",
			Code:    authuc.CodePasswordOrCodeMismatch,
			Message: msgPasswordOrCodeIncorrect,
		}})

	case errors.Is(err, tfc.ErrTwoFactorNotEnabled):
		h.countReissue(r.Context(), "conflict_not_enabled")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict,
			msgTwoFactorNotEnabled,
			[]response.ErrorDetail{{
				Field:   "",
				Code:    tfc.CodeTwoFactorNotEnabled,
				Message: msgTwoFactorNotEnabled,
			}})

	case errors.Is(err, user.ErrUserNotFound):
		h.countReissue(r.Context(), "unauthorized")
		h.logger.Warn("unauthorized recovery code reissue", "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")

	default:
		h.countReissue(r.Context(), "error_internal")
		h.logger.Error("failed to reissue recovery codes",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// reissueFailureReason returns the reason label for the warning log. The HTTP
// response must not distinguish these cases (SPEC-016), but the log can.
func reissueFailureReason(err error) string {
	switch {
	case errors.Is(err, user.ErrPasswordMismatch):
		return "PASSWORD_MISMATCH"
	case errors.Is(err, tfc.ErrTotpCodeMismatch):
		return "TOTP_CODE_MISMATCH"
	default:
		return "ACCOUNT_LOCKED"
	}
}

func (h *TwoFactorHandler) countReissue(ctx context.Context, result string) {
	h.reissueCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
}
