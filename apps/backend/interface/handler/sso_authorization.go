package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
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
	// ErrReauthRequiresSession is a defensive guard; the handler sends 401 before calling
	// Execute when no user is in context, so this mapping is an extra safety net.
	ssouc.CodeReauthRequiresSession: {
		status: http.StatusUnauthorized, code: errCodeUnauthorized, message: "Authentication required",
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

	// Parse the optional request body for the purpose field (SPEC-014).
	purpose, u, done := h.parsePurpose(w, r)
	if done {
		return
	}

	out, err := h.create.Execute(r.Context(), ssouc.CreateAuthorizationInput{
		Provider: chi.URLParam(r, "provider"),
		ClientIP: ip,
		Purpose:  purpose,
		User:     u,
	})
	if err != nil {
		if isReauthPasswordSet(err) {
			response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict,
				"User has a password; reauthenticate with password instead.",
				[]response.ErrorDetail{{Code: ssouc.CodeReauthPasswordSet,
					Message: "User has a password; reauthenticate with password instead."}})
			return
		}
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

// parsePurpose reads the optional JSON body for the purpose field and resolves
// the user from context when purpose is reauth. Returns done=true when the
// handler has already written the response.
func (h *SSOAuthorizationHandler) parsePurpose(
	w http.ResponseWriter, r *http.Request,
) (ssoauthorization.Purpose, user.User, bool) {
	// Body is optional; an absent or empty body defaults to login.
	if r.Body == nil || r.ContentLength == 0 {
		return ssoauthorization.PurposeLogin, nil, false
	}

	var body struct {
		Purpose string `json:"purpose"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return "", nil, true
	}

	var purpose ssoauthorization.Purpose
	switch body.Purpose {
	case "", string(ssoauthorization.PurposeLogin):
		purpose = ssoauthorization.PurposeLogin
	case string(ssoauthorization.PurposeReauth):
		purpose = ssoauthorization.PurposeReauth
	default:
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Invalid purpose",
			[]response.ErrorDetail{{Field: "purpose", Code: "INVALID_PURPOSE",
				Message: "purpose must be \"login\" or \"reauth\""}})
		return "", nil, true
	}

	if purpose == ssoauthorization.PurposeReauth {
		ctxUser, ok := r.Context().Value(ctxkey.User).(user.User)
		if !ok || ctxUser == nil {
			response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
			return "", nil, true
		}
		return purpose, ctxUser, false
	}

	return purpose, nil, false
}

// isReauthPasswordSet reports whether err wraps ErrReauthPasswordSet, used to
// write the 409 details response without going through writeDomainError's
// flat code→status map (which cannot carry details).
func isReauthPasswordSet(err error) bool {
	return errors.Is(err, ssouc.ErrReauthPasswordSet)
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
