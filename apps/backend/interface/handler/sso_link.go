package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoLinkCookieName = "sso_link"
	msgSSOLinkGone    = "SSO link request has expired"

	// errDetailSSOEmailAnotherMethod tells the SPA to show "sign in to this
	// account with another method" (SPEC-012). Field stays empty because the
	// conflict is not about a request field.
	errDetailSSOEmailAnotherMethod = "SSO_EMAIL_ANOTHER_METHOD"
	msgSSOEmailAnotherMethod       = "Sign in to this account with another method"

	// msgLinkUnauthorized is shared by the wrong password, the wrong code and
	// the lock so the response does not tell them apart (SPEC-016).
	msgLinkUnauthorized = "Invalid password or code"

	// metricSSOLinkCompletions is the counter name for POST /auth/sso/links/current.
	metricSSOLinkCompletions = "sso_link_completions_total"

	// labelProvider and labelResult are the attribute keys on the completions
	// counter, so callers can slice by IdP and by outcome (SPEC-012).
	labelProvider = "provider"
	labelResult   = "result"

	// providerUnknown is the provider label used before the link request is
	// looked up, so metrics always carry a non-empty provider value.
	providerUnknown = "unknown"
)

type GetCurrentLinkExecutor interface {
	Execute(ctx context.Context, token ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error)
}

type CancelLinkExecutor interface {
	Execute(ctx context.Context, token ssolinkrequest.Token) error
}

// LinkIdentityExecutor is the port for the POST /auth/sso/links/current
// usecase (SPEC-012).
type LinkIdentityExecutor interface {
	Execute(ctx context.Context, in ssouc.LinkIdentityInput) (ssouc.LinkIdentityOutput, error)
}

type SSOLinkHandler struct {
	getCurrent  GetCurrentLinkExecutor
	cancel      CancelLinkExecutor
	link        LinkIdentityExecutor
	completions metric.Int64Counter
	logger      *slog.Logger
}

// NewSSOLinkHandler constructs the handler and registers the completions
// counter. Any metric registration error is forwarded to otel.Handle so it
// does not block startup.
func NewSSOLinkHandler(
	g GetCurrentLinkExecutor,
	c CancelLinkExecutor,
	l LinkIdentityExecutor,
	mp metric.MeterProvider,
	logger *slog.Logger,
) *SSOLinkHandler {
	meter := mp.Meter("sso_link")
	counter, err := meter.Int64Counter(metricSSOLinkCompletions,
		metric.WithDescription("Total SSO link confirmation attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &SSOLinkHandler{
		getCurrent:  g,
		cancel:      c,
		link:        l,
		completions: counter,
		logger:      logger,
	}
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
	b, err := json.Marshal(api.SSOLinkResponse{
		Email: openapi_types.Email(out.Email), TwoFactorEnabled: out.TwoFactorEnabled,
	})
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

// CompleteLink confirms a pending SSO link: it verifies the account password
// and, on success, links the IdP account and starts a session (SPEC-012). The
// sso_link cookie is expired on every 410 (gone) and on success; other errors
// leave it intact so a transient failure does not send the user back to the
// start of the flow.
func (h *SSOLinkHandler) CompleteLink(w http.ResponseWriter, r *http.Request) {
	token, ok := ssoLinkToken(r)
	if !ok {
		clearSSOLinkCookie(w)
		h.addCompletion(r.Context(), providerUnknown, "expired")
		response.WriteError(w, http.StatusGone, errCodeGone, msgSSOLinkGone)
		return
	}

	var body api.CompleteSSOLinkJSONRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.addCompletion(r.Context(), providerUnknown, "error_validation")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	var code string
	if body.Code != nil {
		code = *body.Code
	}
	out, err := h.link.Execute(r.Context(), ssouc.LinkIdentityInput{
		Token:    token,
		Password: body.Password,
		Code:     code,
	})

	provider := out.Provider
	if provider == "" {
		provider = providerUnknown
	}

	if err != nil {
		h.writeCompleteLinkError(w, r, err, provider)
		return
	}

	respBody, err := marshalUserResponse(out.Auth.User)
	if err != nil {
		h.logger.Error("failed to marshal sso link complete response", "error", err)
		h.addCompletion(r.Context(), provider, "error_internal")
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}

	clearSSOLinkCookie(w)
	setSessionCookie(w, out.Auth.SessionToken.String())
	h.addCompletion(r.Context(), provider, "linked")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

// writeCompleteLinkError translates a CompleteLink usecase error to the
// appropriate HTTP response and records the metric.
func (h *SSOLinkHandler) writeCompleteLinkError(
	w http.ResponseWriter, r *http.Request, err error, provider string,
) {
	var ve *domain.ValidationError
	var de *domain.DomainError

	switch {
	case errors.As(err, &ve):
		h.addCompletion(r.Context(), provider, "error_validation")
		writeValidationError(w, ve)

	case errors.As(err, &de):
		switch de.Code() {
		case ssolinkrequest.CodeSSOLinkRequestNotFound, ssolinkrequest.CodeSSOLinkRequestExpired:
			clearSSOLinkCookie(w)
			h.addCompletion(r.Context(), provider, "expired")
			response.WriteError(w, http.StatusGone, errCodeGone, msgSSOLinkGone)

		case user.CodePasswordMismatch, tfc.CodeTotpCodeMismatch:
			h.addCompletion(r.Context(), provider, "password_mismatch")
			response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, msgLinkUnauthorized)

		case ssouc.CodeLinkAccountLocked:
			// 401 intentionally matches ErrPasswordMismatch so callers cannot
			// distinguish a locked account from a wrong password (SPEC-012).
			h.addCompletion(r.Context(), provider, "locked")
			response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, msgLinkUnauthorized)

		case ssouc.CodeLinkTwoFactorRequired:
			// Counted apart from error_validation: it asks the page to show the
			// code input and is not a wrong input (SPEC-016).
			h.addCompletion(r.Context(), provider, "two_factor_required")
			response.WriteValidationError(w, []response.ErrorDetail{{
				Field: "code", Code: ssouc.CodeLinkTwoFactorRequired, Message: "Authenticator code is required",
			}})

		case useridentity.CodeIdentityAlreadyLinked:
			h.addCompletion(r.Context(), provider, "conflict")
			response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, "SSO account already linked",
				[]response.ErrorDetail{{Code: errDetailSSOEmailAnotherMethod, Message: msgSSOEmailAnotherMethod}})

		default:
			h.logger.Error("unexpected domain error in sso link complete", "error", err, "path", route.Pattern(r))
			h.addCompletion(r.Context(), provider, "error_internal")
			response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		}

	default:
		h.logger.Error("internal error in sso link complete", "error", err, "path", route.Pattern(r))
		h.addCompletion(r.Context(), provider, "error_internal")
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *SSOLinkHandler) addCompletion(ctx context.Context, provider, result string) {
	h.completions.Add(ctx, 1,
		metric.WithAttributes(
			attribute.String(labelProvider, provider),
			attribute.String(labelResult, result),
		),
	)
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
