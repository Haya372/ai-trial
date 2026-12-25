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
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	metricTwoFactorChallenges = "two_factor_challenges_total"
	msgTwoFactorLoginGone     = "Login has expired"
	// msgCodeIncorrect is shared by a wrong code and the lock, so the
	// response does not tell them apart (SPEC-016).
	msgCodeIncorrect = "Code is incorrect"
)

// CompleteTwoFactorLoginExecutor is satisfied by
// authuc.CompleteTwoFactorLoginCommand.
type CompleteTwoFactorLoginExecutor interface {
	Execute(ctx context.Context, in authuc.CompleteTwoFactorLoginInput) (authuc.CompleteTwoFactorLoginOutput, error)
}

type TwoFactorLoginHandler struct {
	complete   CompleteTwoFactorLoginExecutor
	challenges metric.Int64Counter
	logger     *slog.Logger
}

func NewTwoFactorLoginHandler(
	c CompleteTwoFactorLoginExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *TwoFactorLoginHandler {
	counter, err := mp.Meter("auth").Int64Counter(metricTwoFactorChallenges,
		metric.WithDescription("Total second-step login attempts with two-factor authentication"))
	if err != nil {
		otel.Handle(err)
	}
	return &TwoFactorLoginHandler{complete: c, challenges: counter, logger: logger}
}

type twoFactorLoginResponseBody struct {
	userResponseBody

	RecoveryCodeRemaining *int `json:"recoveryCodeRemaining,omitempty"`
}

// CompleteLogin handles POST /auth/login/two-factor. The two_factor cookie is
// expired on success and on every 410; a wrong code keeps it, because the
// challenge stays usable until it expires (SPEC-016).
func (h *TwoFactorLoginHandler) CompleteLogin(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(twoFactorCookieName)
	if err != nil || c.Value == "" {
		h.writeGone(w, r.Context())
		return
	}

	var body api.CompleteTwoFactorLoginJSONRequestBody
	if err := decodeJSONBody(r, &body); err != nil {
		h.count(r.Context(), "error_validation", authuc.SecondFactorUnknown)
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	out, err := h.complete.Execute(r.Context(), authuc.CompleteTwoFactorLoginInput{
		Token: twofactorchallenge.NewToken(c.Value), Code: body.Code, RecoveryCode: body.RecoveryCode,
	})
	if err != nil {
		h.writeError(w, r, out.SecondFactor, err)
		return
	}

	respBody, err := json.Marshal(twoFactorLoginResponseBody{
		userResponseBody:      toUserResponseBody(out.User),
		RecoveryCodeRemaining: out.RecoveryCodeRemaining,
	})
	if err != nil {
		h.count(r.Context(), "error_internal", out.SecondFactor)
		h.logger.Error("failed to marshal two-factor login response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	h.count(r.Context(), string(authuc.LoginStatusLoggedIn), out.SecondFactor)
	clearTwoFactorCookie(w)
	setSessionCookie(w, out.SessionToken.String())
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

func (h *TwoFactorLoginHandler) writeError(
	w http.ResponseWriter, r *http.Request, factor authuc.SecondFactor, err error,
) {
	ctx := r.Context()
	ve, isValidation := errors.AsType[*domain.ValidationError](err)

	switch {
	case isValidation:
		h.count(ctx, "error_validation", authuc.SecondFactorUnknown)
		writeValidationError(w, ve)

	case errors.Is(err, tfc.ErrTotpCodeMismatch), errors.Is(err, tfc.ErrRecoveryCodeMismatch):
		h.count(ctx, "code_mismatch", factor)
		h.logger.Warn("two-factor login failed", "reason", "code_mismatch", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, msgCodeIncorrect)

	case errors.Is(err, authuc.ErrAccountLocked):
		h.count(ctx, "locked", factor)
		h.logger.Warn("two-factor login failed", "reason", "locked", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, msgCodeIncorrect)

	case errors.Is(err, twofactorchallenge.ErrTwoFactorChallengeNotFound),
		errors.Is(err, twofactorchallenge.ErrTwoFactorChallengeExpired):
		h.writeGone(w, ctx)

	default:
		h.count(ctx, "error_internal", factor)
		h.logger.Error("failed to complete two-factor login", "error", err, "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writeGone sends the user back to the password step, so the cookie that can
// no longer be used is expired too (SPEC-016).
func (h *TwoFactorLoginHandler) writeGone(w http.ResponseWriter, ctx context.Context) {
	h.count(ctx, "expired", authuc.SecondFactorUnknown)
	clearTwoFactorCookie(w)
	response.WriteError(w, http.StatusGone, errCodeGone, msgTwoFactorLoginGone)
}

func (h *TwoFactorLoginHandler) count(ctx context.Context, result string, factor authuc.SecondFactor) {
	h.challenges.Add(ctx, 1, metric.WithAttributes(
		attribute.String(labelResult, result), attribute.String(labelSecondFactor, string(factor)),
	))
}

// clearTwoFactorCookie keeps the attributes the login sets, so the expired
// cookie differs from the original only in value and Max-Age.
func clearTwoFactorCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     twoFactorCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}
