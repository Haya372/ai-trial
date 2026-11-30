package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

type RequestPasswordResetExecutor interface {
	Execute(ctx context.Context, in authuc.RequestPasswordResetInput) error
}

type ResetPasswordExecutor interface {
	Execute(ctx context.Context, in authuc.ResetPasswordInput) error
}

type PasswordResetHandler struct {
	request RequestPasswordResetExecutor
	reset   ResetPasswordExecutor
	logger  *slog.Logger
}

func NewPasswordResetHandler(
	req RequestPasswordResetExecutor, reset ResetPasswordExecutor, logger *slog.Logger,
) *PasswordResetHandler {
	return &PasswordResetHandler{request: req, reset: reset, logger: logger}
}

// RequestPasswordReset answers 202 for registered and unknown emails alike,
// so the response does not reveal registration (SPEC-011).
func (h *PasswordResetHandler) RequestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var body api.RequestPasswordResetJSONRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	err := h.request.Execute(r.Context(), authuc.RequestPasswordResetInput{Email: string(body.Email)})
	if err != nil {
		writeDomainError(w, r, h.logger, err, nil)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

const msgResetLinkInvalid = "Password reset link is invalid or has expired"

// An unknown, used, replaced or expired token all get the same response, so
// it does not tell which of them happened (SPEC-011).
var resetPasswordErrors = map[string]domainErrorResponse{
	passwordresettoken.CodePasswordResetTokenNotFound: {
		status: http.StatusGone, code: errCodeGone, message: msgResetLinkInvalid,
	},
	passwordresettoken.CodePasswordResetTokenExpired: {
		status: http.StatusGone, code: errCodeGone, message: msgResetLinkInvalid,
	},
}

// ResetPassword does not set a session cookie: the user logs in again with
// the new password (SPEC-011).
func (h *PasswordResetHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	var body api.ResetPasswordJSONRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	err := h.reset.Execute(r.Context(), authuc.ResetPasswordInput{Token: body.Token, Password: body.Password})
	if err != nil {
		writeDomainError(w, r, h.logger, err, resetPasswordErrors)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
