package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

type RequestPasswordResetExecutor interface {
	Execute(ctx context.Context, in authuc.RequestPasswordResetInput) error
}

type PasswordResetHandler struct {
	request RequestPasswordResetExecutor
	logger  *slog.Logger
}

func NewPasswordResetHandler(req RequestPasswordResetExecutor, logger *slog.Logger) *PasswordResetHandler {
	return &PasswordResetHandler{request: req, logger: logger}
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
