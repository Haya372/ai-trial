package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoLinkCookieName = "sso_link"
	msgSSOLinkGone    = "SSO link request has expired"
)

type GetCurrentLinkExecutor interface {
	Execute(ctx context.Context, token ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error)
}

type CancelLinkExecutor interface {
	Execute(ctx context.Context, token ssolinkrequest.Token) error
}

type SSOLinkHandler struct {
	getCurrent GetCurrentLinkExecutor
	cancel     CancelLinkExecutor
	logger     *slog.Logger
}

func NewSSOLinkHandler(g GetCurrentLinkExecutor, c CancelLinkExecutor, logger *slog.Logger) *SSOLinkHandler {
	return &SSOLinkHandler{getCurrent: g, cancel: c, logger: logger}
}

// An unknown, replaced, cancelled or expired request, or one whose user was
// deleted, all get the same 410 so the link page shows the expiry message
// (SPEC-012).
var ssoLinkErrors = map[string]domainErrorResponse{
	ssolinkrequest.CodeSSOLinkRequestNotFound: {
		status: http.StatusGone, code: errCodeGone, message: msgSSOLinkGone,
	},
	ssolinkrequest.CodeSSOLinkRequestExpired: {
		status: http.StatusGone, code: errCodeGone, message: msgSSOLinkGone,
	},
}

// GetCurrentLink expires the cookie along with every 410 so the browser stops
// resending a token that can no longer be used (SPEC-012).
func (h *SSOLinkHandler) GetCurrentLink(w http.ResponseWriter, r *http.Request) {
	token, ok := ssoLinkToken(r)
	if !ok {
		clearSSOLinkCookie(w)
		response.WriteError(w, http.StatusGone, errCodeGone, msgSSOLinkGone)
		return
	}
	out, err := h.getCurrent.Execute(r.Context(), token)
	if err != nil {
		if errors.Is(err, ssolinkrequest.ErrSSOLinkRequestNotFound) ||
			errors.Is(err, ssolinkrequest.ErrSSOLinkRequestExpired) {
			clearSSOLinkCookie(w)
		}
		writeDomainError(w, r, h.logger, err, ssoLinkErrors)
		return
	}
	b, err := json.Marshal(api.SSOLinkResponse{Email: openapi_types.Email(out.Email)})
	if err != nil {
		h.logger.Error("failed to marshal sso link response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// CancelLink answers 204 even without a valid cookie so cancelling is
// idempotent, and expires the cookie even on a 500 so a failed cancel does
// not bring the user back to the link page they chose to leave (SPEC-012).
func (h *SSOLinkHandler) CancelLink(w http.ResponseWriter, r *http.Request) {
	clearSSOLinkCookie(w)
	if token, ok := ssoLinkToken(r); ok {
		if err := h.cancel.Execute(r.Context(), token); err != nil {
			writeDomainError(w, r, h.logger, err, nil)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func ssoLinkToken(r *http.Request) (ssolinkrequest.Token, bool) {
	c, err := r.Cookie(ssoLinkCookieName)
	if err != nil || c.Value == "" {
		return ssolinkrequest.Token{}, false
	}
	return ssolinkrequest.NewToken(c.Value), true
}

// clearSSOLinkCookie keeps the attributes the callback sets (SPEC-012), so
// the expired cookie differs from the original only in value and Max-Age.
func clearSSOLinkCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     ssoLinkCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}
