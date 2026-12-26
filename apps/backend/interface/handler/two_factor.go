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
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	metricTwoFactorEnablements             = "two_factor_enablements_total"
	metricTwoFactorRecoveryCodeReissuances = "two_factor_recovery_code_reissuances_total"
	opStartTwoFactorRegistration           = "two-factor registration start"

	msgTwoFactorPasswordRequired = "Set a password before enabling two-factor authentication"
	msgTwoFactorAlreadyEnabled   = "Two-factor authentication is already enabled"
	msgTwoFactorNotEnabled       = "Two-factor authentication is not enabled"
)

// StartRegistrationExecutor is satisfied by twofactor.StartRegistrationCommand.
type StartRegistrationExecutor interface {
	Execute(ctx context.Context, in twofactor.StartRegistrationInput) (twofactor.StartRegistrationOutput, error)
}

// EnableTwoFactorExecutor is satisfied by twofactor.EnableCommand.
type EnableTwoFactorExecutor interface {
	Execute(ctx context.Context, in twofactor.EnableInput) (twofactor.EnableOutput, error)
}

// ReissueRecoveryCodesExecutor is satisfied by authuc.ReissueRecoveryCodesCommand.
type ReissueRecoveryCodesExecutor interface {
	Execute(ctx context.Context, in authuc.ReissueRecoveryCodesInput) (authuc.ReissueRecoveryCodesOutput, error)
}

// TwoFactorHandler handles two-factor authentication operations.
type TwoFactorHandler struct {
	start               StartRegistrationExecutor
	enable              EnableTwoFactorExecutor
	reissue             ReissueRecoveryCodesExecutor
	disable             DisableTwoFactorExecutor
	enablementsCounter  metric.Int64Counter
	reissueCounter      metric.Int64Counter
	disablementsCounter metric.Int64Counter
	logger              *slog.Logger
}

func NewTwoFactorHandler(
	start StartRegistrationExecutor,
	enable EnableTwoFactorExecutor,
	reissue ReissueRecoveryCodesExecutor,
	disable DisableTwoFactorExecutor,
	mp metric.MeterProvider,
	logger *slog.Logger,
) *TwoFactorHandler {
	meter := mp.Meter("two_factor")
	enablements, err := meter.Int64Counter(metricTwoFactorEnablements,
		metric.WithDescription("Total two-factor authentication enablement requests"))
	if err != nil {
		otel.Handle(err)
	}
	reissuances, err := meter.Int64Counter(metricTwoFactorRecoveryCodeReissuances,
		metric.WithDescription("Total recovery code reissuance attempts"))
	if err != nil {
		otel.Handle(err)
	}
	disablements, err := meter.Int64Counter(metricTwoFactorDisablements,
		metric.WithDescription("Total two-factor authentication disablement attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &TwoFactorHandler{
		start: start, enable: enable, reissue: reissue, disable: disable,
		enablementsCounter: enablements, reissueCounter: reissuances, disablementsCounter: disablements,
		logger: logger,
	}
}

// StartRegistration handles POST /auth/me/two-factor-authentication/registrations.
// It counts the 401s it answers itself; those RequireAuth answers before the
// handler runs cannot be counted here.
func (h *TwoFactorHandler) StartRegistration(w http.ResponseWriter, r *http.Request) {
	u, okUser := r.Context().Value(ctxkey.User).(user.User)
	sess, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	if !okUser || !okSession {
		h.countEnablement(r.Context(), "unauthorized")
		h.logger.Warn("unauthorized "+opStartTwoFactorRegistration, "path", route.Pattern(r))
		writeReauthUnauthorized(w)
		return
	}

	out, err := h.start.Execute(r.Context(), twofactor.StartRegistrationInput{User: u, Session: sess})
	if err != nil {
		h.writeStartError(w, r, u, err)
		return
	}
	body, err := json.Marshal(api.StartTwoFactorRegistrationResponse{
		Secret: out.Secret.Base32(), OtpauthUri: out.RegistrationURI.Value(),
	})
	if err != nil {
		h.countEnablement(r.Context(), "error_internal")
		h.logger.Error("failed to marshal two-factor registration response",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	h.countEnablement(r.Context(), "registration_started")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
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

func (h *TwoFactorHandler) writeStartError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	switch {
	case errors.Is(err, authuc.ErrReauthRequired):
		h.countEnablement(r.Context(), "reauth_required")
		writeReauthRequired(w)

	case errors.Is(err, totpregistration.ErrPasswordRequired):
		h.countEnablement(r.Context(), "conflict_password_required")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorPasswordRequired,
			[]response.ErrorDetail{{Code: totpregistration.CodePasswordRequired, Message: msgTwoFactorPasswordRequired}})

	case errors.Is(err, tfc.ErrTwoFactorAlreadyEnabled):
		h.countEnablement(r.Context(), "conflict_already_enabled")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorAlreadyEnabled,
			[]response.ErrorDetail{{
				Code: tfc.CodeTwoFactorAlreadyEnabled, Message: msgTwoFactorAlreadyEnabled,
			}})

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		h.countEnablement(r.Context(), "unauthorized")
		writeSignedOut(w, r, h.logger, u, opStartTwoFactorRegistration, err)

	default:
		h.countEnablement(r.Context(), "error_internal")
		h.logger.Error("failed to start two-factor registration",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *TwoFactorHandler) countEnablement(ctx context.Context, result string) {
	h.enablementsCounter.Add(ctx, 1, metric.WithAttributes(attribute.String(labelResult, result)))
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
