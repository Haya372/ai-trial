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

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	metricTwoFactorEnablements   = "two_factor_enablements_total"
	opStartTwoFactorRegistration = "two-factor registration start"

	msgTwoFactorPasswordRequired = "Set a password before enabling two-factor authentication"
	msgTwoFactorAlreadyEnabled   = "Two-factor authentication is already enabled"
)

// StartRegistrationExecutor is satisfied by twofactor.StartRegistrationCommand.
type StartRegistrationExecutor interface {
	Execute(ctx context.Context, in twofactor.StartRegistrationInput) (twofactor.StartRegistrationOutput, error)
}

type TwoFactorHandler struct {
	start              StartRegistrationExecutor
	enablementsCounter metric.Int64Counter
	logger             *slog.Logger
}

func NewTwoFactorHandler(
	start StartRegistrationExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *TwoFactorHandler {
	counter, err := mp.Meter("two_factor").Int64Counter(metricTwoFactorEnablements,
		metric.WithDescription("Total two-factor authentication enablement requests"))
	if err != nil {
		otel.Handle(err)
	}
	return &TwoFactorHandler{start: start, enablementsCounter: counter, logger: logger}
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

func (h *TwoFactorHandler) writeStartError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	switch {
	case errors.Is(err, authuc.ErrReauthRequired):
		h.countEnablement(r.Context(), "reauth_required")
		writeReauthRequired(w)

	case errors.Is(err, totpregistration.ErrPasswordRequired):
		h.countEnablement(r.Context(), "conflict_password_required")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorPasswordRequired,
			[]response.ErrorDetail{{Code: totpregistration.CodePasswordRequired, Message: msgTwoFactorPasswordRequired}})

	case errors.Is(err, twofactorcredential.ErrTwoFactorAlreadyEnabled):
		h.countEnablement(r.Context(), "conflict_already_enabled")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorAlreadyEnabled,
			[]response.ErrorDetail{{
				Code: twofactorcredential.CodeTwoFactorAlreadyEnabled, Message: msgTwoFactorAlreadyEnabled,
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
