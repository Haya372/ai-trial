package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoStateCookieName    = "sso_state"
	ssoLinkCookieMaxAge   = 600 // 10 minutes (SPEC-012)
	ssoCallbackMeterName  = "github.com/Haya372/ai-trial/backend/interface/handler"
	ssoReauthMeterName    = "sso_reauth"
	errCodeIDPError       = "IDP_ERROR"
	ssoResultValidation   = "error_validation"
	codeDetailSSOState    = "SSO_STATE_INVALID"
	ssoResultStateInvalid = "state_invalid"
	ssoStateField         = "state"
)

// CompleteAuthorizationExecutor processes the IdP callback.
type CompleteAuthorizationExecutor interface {
	Execute(ctx context.Context, in ssouc.CompleteAuthorizationInput) (ssouc.CompleteAuthorizationOutput, error)
}

// IdentityProviderLookup normalises the provider label in metrics so that an
// arbitrary path value does not inflate cardinality (SPEC-012).
type IdentityProviderLookup interface {
	Has(provider string) bool
}

// SSOCallbackHandler handles POST /auth/sso/{provider}/callback.
type SSOCallbackHandler struct {
	exec          CompleteAuthorizationExecutor
	providers     IdentityProviderLookup
	counter       metric.Int64Counter
	histogram     metric.Float64Histogram
	reauthCounter metric.Int64Counter // reauthentications_total{method="sso"}
	logger        *slog.Logger
}

// NewSSOCallbackHandler wires the handler and initialises OTel instruments.
func NewSSOCallbackHandler(
	e CompleteAuthorizationExecutor,
	providers IdentityProviderLookup,
	mp metric.MeterProvider,
	logger *slog.Logger,
) (*SSOCallbackHandler, error) {
	meter := mp.Meter(ssoCallbackMeterName)

	counter, errCounter := meter.Int64Counter(
		"sso_callbacks_total",
		metric.WithDescription("Total SSO callback responses"),
	)
	histogram, errHistogram := meter.Float64Histogram(
		"sso_callback_duration_seconds",
		metric.WithDescription("SSO callback handler latency"),
		metric.WithUnit("s"),
	)
	// reauthentications_total is shared with ReauthenticationHandler (method=password).
	// OpenTelemetry aggregates same-named counters from different meters into one series.
	reauthCounter, errReauth := mp.Meter(ssoReauthMeterName).Int64Counter(
		"reauthentications_total",
		metric.WithDescription("Total reauthentication responses"),
	)
	if err := errors.Join(errCounter, errHistogram, errReauth); err != nil {
		otel.Handle(err)
	}

	return &SSOCallbackHandler{
		exec:          e,
		providers:     providers,
		counter:       counter,
		histogram:     histogram,
		reauthCounter: reauthCounter,
		logger:        logger,
	}, nil
}

// ssoCallbackRequestBody is the JSON body of POST /auth/sso/{provider}/callback.
type ssoCallbackRequestBody struct {
	Code  string `json:"code"`
	State string `json:"state"`
}

// ssoCallbackResponseBody is the JSON body returned to the client.
type ssoCallbackResponseBody struct {
	Status string `json:"status"`
	Email  string `json:"email,omitempty"`
}

// Callback processes the IdP redirect.
func (h *SSOCallbackHandler) Callback(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	ctx := r.Context()
	provider := chi.URLParam(r, "provider")

	// Normalise the provider label to prevent arbitrary path values from
	// inflating metric cardinality (SPEC-012).
	providerLabel := provider
	if !h.providers.Has(provider) {
		providerLabel = "unknown"
	}

	result := "error_internal"
	var out ssouc.CompleteAuthorizationOutput
	defer func() {
		dur := time.Since(start).Seconds()
		if out.Purpose == ssoauthorization.PurposeReauth {
			// Reauth callbacks go to reauthentications_total only (SPEC-014).
			h.reauthCounter.Add(ctx, 1, metric.WithAttributes(
				attribute.String("method", "sso"),
				attribute.String("result", result),
			))
		} else {
			attrs := attribute.NewSet(
				attribute.String("provider", providerLabel),
			)
			h.histogram.Record(ctx, dur, metric.WithAttributeSet(attrs))
			h.counter.Add(ctx, 1, metric.WithAttributes(
				attribute.String("provider", providerLabel),
				attribute.String("result", result),
			))
		}
	}()

	var body ssoCallbackRequestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		result = ssoResultValidation
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}
	if body.Code == "" || body.State == "" {
		result = ssoResultValidation
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "code and state are required")
		return
	}

	cookieState := ""
	if c, err := r.Cookie(ssoStateCookieName); err == nil {
		cookieState = c.Value
	}

	sessionToken := ""
	if c, err := r.Cookie("session_id"); err == nil {
		sessionToken = c.Value
	}

	var err error
	out, err = h.exec.Execute(ctx, ssouc.CompleteAuthorizationInput{
		Provider:     provider,
		Code:         body.Code,
		State:        body.State,
		CookieState:  cookieState,
		SessionToken: sessionToken,
	})
	if err != nil {
		h.writeCallbackError(w, err, &result, out.Purpose)
		return
	}

	clearSSOStateCookie(w)
	h.writeCallbackSuccess(w, out, &result)
}

// writeCallbackError routes to the reauth or login error handler (SPEC-014).
func (h *SSOCallbackHandler) writeCallbackError(
	w http.ResponseWriter, err error, result *string, purpose ssoauthorization.Purpose,
) {
	if purpose == ssoauthorization.PurposeReauth {
		h.writeReauthError(w, err, result)
		return
	}
	h.writeLoginError(w, err, result, purpose)
}

// writeReauthError handles errors from the reauth callback flow (SPEC-014).
// It covers the reauth-specific codes and delegates shared IdP/internal errors
// to writeLoginError.
func (h *SSOCallbackHandler) writeReauthError(w http.ResponseWriter, err error, result *string) {
	switch {
	case errors.Is(err, ssouc.ErrReauthUnauthorized):
		*result = "unauthorized"
		clearSSOStateCookie(w)
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")

	case errors.Is(err, ssouc.ErrReauthPasswordSet):
		*result = "password_set"
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict,
			"User has a password; reauthenticate with password instead.",
			[]response.ErrorDetail{{Code: ssouc.CodeReauthPasswordSet,
				Message: "User has a password; reauthenticate with password instead."}})

	case errors.Is(err, ssouc.ErrReauthIdentityMismatch):
		*result = "identity_mismatch"
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Identity mismatch",
			[]response.ErrorDetail{{Code: ssouc.CodeReauthIdentityMismatch,
				Message: "The identity returned by the provider does not match the linked identity"}})

	case errors.Is(err, ssouc.ErrReauthStale):
		*result = "stale_auth"
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Authentication is stale",
			[]response.ErrorDetail{{Code: ssouc.CodeReauthStale,
				Message: "The identity provider did not perform a fresh authentication"}})

	case errors.Is(err, ssouc.ErrReauthSessionUserMismatch):
		*result = ssoResultStateInvalid
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Invalid SSO state",
			[]response.ErrorDetail{{Code: codeDetailSSOState,
				Message: "Session user does not match the authorization"}})

	case errors.Is(err, ssoauthorization.ErrSSOAuthorizationExpired),
		errors.Is(err, ssoauthorization.ErrSSOAuthorizationProviderMismatch):
		*result = ssoResultStateInvalid
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Invalid SSO state",
			[]response.ErrorDetail{{Field: ssoStateField, Code: codeDetailSSOState,
				Message: "SSO state is invalid or expired"}})

	case errors.Is(err, ssouc.ErrIdentityProviderFailed):
		*result = "error_idp"
		clearSSOStateCookie(w)
		h.logger.Warn("identity provider error in SSO reauth callback", "error", err)
		response.WriteError(w, http.StatusBadGateway, errCodeIDPError, "Identity provider failed")

	default:
		*result = "error_internal"
		clearSSOStateCookie(w)
		h.logger.Error("internal error in SSO reauth callback", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

// writeLoginError handles errors from the login callback flow (SPEC-012) plus
// shared state errors whose metric label depends on the resolved purpose.
func (h *SSOCallbackHandler) writeLoginError(
	w http.ResponseWriter, err error, result *string, purpose ssoauthorization.Purpose,
) {
	switch {
	case errors.Is(err, ssouc.ErrUnknownIdentityProvider):
		*result = ssoResultValidation
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Unknown identity provider")

	case errors.Is(err, ssouc.ErrSSOStateMismatch):
		*result = "error_state_invalid"
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Invalid SSO state",
			[]response.ErrorDetail{{Field: ssoStateField, Code: codeDetailSSOState, Message: "SSO state is invalid"}})

	case errors.Is(err, ssoauthorization.ErrSSOAuthorizationNotFound),
		errors.Is(err, ssoauthorization.ErrSSOAuthorizationExpired),
		errors.Is(err, ssoauthorization.ErrSSOAuthorizationProviderMismatch):
		if purpose == ssoauthorization.PurposeReauth {
			*result = ssoResultStateInvalid
		} else {
			*result = "error_state_invalid"
		}
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Invalid SSO state",
			[]response.ErrorDetail{{Field: ssoStateField, Code: codeDetailSSOState,
				Message: "SSO state is invalid or expired"}})

	case errors.Is(err, ssouc.ErrSSOEmailUnverified):
		*result = "error_email_unverified"
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusBadRequest, errCodeValidation, "Email not verified",
			[]response.ErrorDetail{{
				Field: "email", Code: "SSO_EMAIL_UNVERIFIED",
				Message: "Email address is not verified by the identity provider",
			}})

	case errors.Is(err, ssouc.ErrSSOEmailAnotherMethod):
		*result = "error_email_conflict"
		clearSSOStateCookie(w)
		response.WriteErrorWithDetails(w, http.StatusConflict, errCodeConflict, "Email requires another login method",
			[]response.ErrorDetail{{Code: errDetailSSOEmailAnotherMethod, Message: msgSSOEmailAnotherMethod}})

	case errors.Is(err, ssouc.ErrIdentityProviderFailed):
		*result = "error_idp"
		clearSSOStateCookie(w)
		h.logger.Warn("identity provider error in SSO callback", "error", err)
		response.WriteError(w, http.StatusBadGateway, errCodeIDPError, "Identity provider failed")

	default:
		*result = "error_internal"
		clearSSOStateCookie(w)
		h.logger.Error("internal error in SSO callback", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func (h *SSOCallbackHandler) writeCallbackSuccess(
	w http.ResponseWriter, out ssouc.CompleteAuthorizationOutput, result *string,
) {
	*result = string(out.Status)

	switch out.Status {
	case ssouc.StatusLoggedIn, ssouc.StatusRegistered:
		setSessionCookie(w, out.SessionToken.String())

	case ssouc.StatusLinkRequired:
		setSSOLinkCookie(w, out.LinkToken.String())

	case ssouc.StatusReauthenticated:
		// Reauth success: sso_state is already cleared above.
		// No new session cookie (the existing session was updated in-place).
		*result = "success"

	default:
		h.logger.Error("unexpected SSO callback status", "status", out.Status)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}

	body, err := json.Marshal(ssoCallbackResponseBody{
		Status: string(out.Status),
		Email:  string(out.Email),
	})
	if err != nil {
		h.logger.Error("failed to marshal SSO callback response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func clearSSOStateCookie(w http.ResponseWriter) {
	http.SetCookie(w, ssoStateCookie("", -1))
}

// setSSOLinkCookie sets the sso_link cookie that the link page reads.
// Max-Age 600 matches SPEC-012 (the link request expires in 10 minutes).
func setSSOLinkCookie(w http.ResponseWriter, value string) {
	http.SetCookie(w, &http.Cookie{
		Name:     ssoLinkCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   ssoLinkCookieMaxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}
