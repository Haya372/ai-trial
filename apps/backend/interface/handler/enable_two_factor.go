package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	opEnableTwoFactor = "two-factor enable"

	codeCodeMismatch             = "CODE_MISMATCH"
	msgCodeIncorrect             = "Code is incorrect"
	msgTwoFactorRegistrationGone = "The registration has expired"
)

// EnableTwoFactor handles POST /auth/me/two-factor-authentication. Like
// StartRegistration, which records on the same counter, it counts the 401s
// it answers itself; those RequireAuth answers before the handler runs
// cannot be counted here.
func (h *TwoFactorHandler) EnableTwoFactor(w http.ResponseWriter, r *http.Request) {
	var body api.EnableTwoFactorAuthenticationJSONRequestBody
	u, sess, ok := readSessionRequest(w, r, h.logger, opEnableTwoFactor, &body, h.countEnablement)
	if !ok {
		if !hasSessionInContext(r) {
			h.countEnablement(r.Context(), "unauthorized")
		}
		return
	}

	out, err := h.enable.Execute(r.Context(), twofactor.EnableInput{User: u, Session: sess, Code: body.Code})
	if err != nil {
		h.writeEnableError(w, r, u, err)
		return
	}
	codes := make([]string, len(out.RecoveryCodes))
	for i, p := range out.RecoveryCodes {
		codes[i] = p.Display()
	}
	resp, err := json.Marshal(api.RecoveryCodesResponse{RecoveryCodes: codes})
	if err != nil {
		h.countEnablement(r.Context(), "error_internal")
		h.logger.Error("failed to marshal enabled two-factor response",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	h.countEnablement(r.Context(), "enabled")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(resp)
}

func (h *TwoFactorHandler) writeEnableError(w http.ResponseWriter, r *http.Request, u user.User, err error) {
	ctx := r.Context()
	ve, isValidation := errors.AsType[*domain.ValidationError](err)

	switch {
	case isValidation:
		h.countEnablement(ctx, "error_validation")
		writeValidationError(w, ve)

	case errors.Is(err, tfc.ErrTotpCodeMismatch):
		h.countEnablement(ctx, "code_mismatch")
		response.WriteValidationError(w, []response.ErrorDetail{{
			Field: "code", Code: codeCodeMismatch, Message: msgCodeIncorrect,
		}})

	case errors.Is(err, tfc.ErrTwoFactorAlreadyEnabled):
		h.countEnablement(ctx, "conflict_already_enabled")
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, msgTwoFactorAlreadyEnabled,
			[]response.ErrorDetail{{Code: tfc.CodeTwoFactorAlreadyEnabled, Message: msgTwoFactorAlreadyEnabled}})

	// The SPA answers all three the same way, by starting over (SPEC-016).
	case errors.Is(err, totpregistration.ErrTotpRegistrationNotFound),
		errors.Is(err, totpregistration.ErrTotpRegistrationExpired),
		errors.Is(err, totpregistration.ErrTotpRegistrationSessionMismatch):
		h.countEnablement(ctx, "expired")
		var reason string
		if de, ok := errors.AsType[*domain.DomainError](err); ok {
			reason = de.Code()
		}
		h.logger.Warn("two-factor enable gone", "user_id", u.ID(), "reason", reason, "path", route.Pattern(r))
		response.WriteError(w, http.StatusGone, errCodeGone, msgTwoFactorRegistrationGone)

	case errors.Is(err, user.ErrUserNotFound), errors.Is(err, session.ErrSessionNotFound):
		h.countEnablement(ctx, "unauthorized")
		writeSignedOut(w, r, h.logger, u, opEnableTwoFactor, err)

	default:
		h.countEnablement(ctx, "error_internal")
		h.logger.Error("failed to enable two-factor authentication",
			"error", err, "user_id", u.ID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func hasSessionInContext(r *http.Request) bool {
	_, okUser := r.Context().Value(ctxkey.User).(user.User)
	_, okSession := r.Context().Value(ctxkey.Session).(session.Session)
	return okUser && okSession
}
