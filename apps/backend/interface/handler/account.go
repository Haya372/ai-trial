package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	accountuc "github.com/Haya372/ai-trial/backend/usecase/account"
)

// GetAccountExecutor is satisfied by accountuc.GetAccountQuery.
type GetAccountExecutor interface {
	Execute(ctx context.Context, sess session.Session) (accountuc.GetAccountOutput, error)
}

type AccountHandler struct {
	getAccount GetAccountExecutor
	logger     *slog.Logger
}

func NewAccountHandler(g GetAccountExecutor, logger *slog.Logger) *AccountHandler {
	return &AccountHandler{getAccount: g, logger: logger}
}

// GetAccount handles GET /auth/me/account.
func (h *AccountHandler) GetAccount(w http.ResponseWriter, r *http.Request) {
	sess, ok := r.Context().Value(ctxkey.Session).(session.Session)
	if !ok || sess == nil {
		h.logger.Warn("unauthorized access to GET /auth/me/account", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}

	out, err := h.getAccount.Execute(r.Context(), sess)
	if errors.Is(err, user.ErrUserNotFound) {
		// The user was deleted after RequireAuth resolved the session.
		h.logger.Warn("user not found for GET /auth/me/account",
			"user_id", sess.UserID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}
	if err != nil {
		h.logger.Error("failed to get account", "error", err, "user_id", sess.UserID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}

	respBody, err := json.Marshal(toAccountResponse(out))
	if err != nil {
		h.logger.Error("failed to marshal account response",
			"error", err, "user_id", sess.UserID(), "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

func toAccountResponse(out accountuc.GetAccountOutput) api.AccountResponse {
	resp := api.AccountResponse{
		Id:          out.Account.ID,
		Email:       out.Account.Email,
		DisplayName: out.Account.DisplayName,
		HasPassword: out.Account.HasPassword,
		Identities:  make([]api.AccountIdentityResponse, len(out.Account.Identities)),
		TwoFactor:   api.AccountTwoFactorResponse{Enabled: out.Account.TwoFactor != nil},
		// The enum mirrors session.IssuedVia, which rejects any other value.
		SessionIssuedVia: api.AccountResponseSessionIssuedVia(out.SessionIssuedVia),
	}
	if tf := out.Account.TwoFactor; tf != nil {
		enabledAt := tf.EnabledAt.UTC()
		resp.TwoFactor.EnabledAt = &enabledAt
		remaining := tf.RecoveryCodeRemaining
		resp.TwoFactor.RecoveryCodeRemaining = &remaining
	}
	for i, identity := range out.Account.Identities {
		resp.Identities[i] = api.AccountIdentityResponse{
			Provider: identity.Provider,
			LinkedAt: identity.LinkedAt.UTC(),
		}
	}
	if out.ReauthenticatedUntil != nil {
		until := out.ReauthenticatedUntil.UTC()
		resp.ReauthenticatedUntil = &until
	}
	return resp
}
