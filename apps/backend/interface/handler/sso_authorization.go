package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/interface/route"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

type CreateAuthorizationExecutor interface {
	Execute(ctx context.Context, in ssouc.CreateAuthorizationInput) (ssouc.CreateAuthorizationOutput, error)
}

type SSOAuthorizationHandler struct {
	create CreateAuthorizationExecutor
	logger *slog.Logger
}

func NewSSOAuthorizationHandler(c CreateAuthorizationExecutor, logger *slog.Logger) *SSOAuthorizationHandler {
	return &SSOAuthorizationHandler{create: c, logger: logger}
}

var ssoAuthorizationErrors = map[string]domainErrorResponse{
	ssouc.CodeUnknownIdentityProvider: {
		status: http.StatusBadRequest, code: errCodeValidation, message: "Unknown identity provider",
	},
	ssouc.CodeIdentityProviderFailed: {
		status: http.StatusBadGateway, code: errCodeIDPError, message: "Identity provider failed",
	},
}

func (h *SSOAuthorizationHandler) CreateAuthorization(w http.ResponseWriter, r *http.Request) {
	// Without the client IP the rate limit cannot be checked, so the request
	// is refused like when the limiter fails (ADR-045 decision 8).
	ip, ok := middleware.ClientIPFrom(r.Context())
	if !ok {
		h.logger.Error("client ip missing from request context", "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	out, err := h.create.Execute(r.Context(), ssouc.CreateAuthorizationInput{
		Provider: chi.URLParam(r, "provider"),
		ClientIP: ip,
	})
	if err != nil {
		writeDomainError(w, r, h.logger, err, ssoAuthorizationErrors)
		return
	}
	b, err := json.Marshal(api.SSOAuthorizationResponse{AuthorizationUrl: out.AuthorizationURL})
	if err != nil {
		h.logger.Error("failed to marshal sso authorization response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	setSSOStateCookie(w, out.State)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func setSSOStateCookie(w http.ResponseWriter, state ssoauthorization.State) {
	http.SetCookie(w, ssoStateCookie(state.String(), int(ssoauthorization.ExpiryDuration.Seconds())))
}

// ssoStateCookie builds both the sso_state cookie and its deletion, because a
// browser deletes a cookie only when the attributes match (SPEC-012).
func ssoStateCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     ssoStateCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
}
