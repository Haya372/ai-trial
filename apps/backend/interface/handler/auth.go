package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	"github.com/Haya372/ai-trial/backend/domain/user"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler/response"
	"github.com/Haya372/ai-trial/backend/interface/route"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

// userResponseBody is the JSON shape for user responses (id, email, displayName).
// Defined here because oapi-codegen v2 inlines these fields per-operation rather
// than generating a standalone UserResponse component type.
type userResponseBody struct {
	ID          openapi_types.UUID  `json:"id"`
	Email       openapi_types.Email `json:"email"`
	DisplayName string              `json:"displayName"`
}

// loggedInResponseBody keeps the user fields at the top level, as SPEC-001
// returned them, and only adds status (SPEC-016).
type loggedInResponseBody struct {
	userResponseBody

	Status authuc.LoginStatus `json:"status"`
}

type twoFactorRequiredResponseBody struct {
	Status authuc.LoginStatus `json:"status"`
}

const (
	cookieName   = "session_id"
	cookieMaxAge = 30 * 24 * 60 * 60

	twoFactorCookieName   = "two_factor"
	twoFactorCookieMaxAge = int(twofactorchallenge.ExpiryDuration / time.Second)

	metricLogins        = "logins_total"
	labelTwoFactorState = "two_factor_state"
	// The second factor of a login is counted by two_factor_challenges_total,
	// so logins_total always labels it "-" (SPEC-016).
	secondFactorNone = "-"

	errCodeConflict     = "CONFLICT"
	errCodeUnauthorized = "UNAUTHORIZED"
	errCodeInternal     = "INTERNAL_ERROR"
	errCodeValidation   = "VALIDATION_ERROR"
)

type SignupExecutor interface {
	Execute(ctx context.Context, in authuc.SignupInput) (*authuc.AuthOutput, error)
}

type LoginExecutor interface {
	Execute(ctx context.Context, in authuc.LoginInput) (*authuc.LoginOutput, error)
}

type LogoutExecutor interface {
	Execute(ctx context.Context, token session.Token) error
}

type AuthHandler struct {
	signup        SignupExecutor
	login         LoginExecutor
	logout        LogoutExecutor
	loginsCounter metric.Int64Counter
	logger        *slog.Logger
}

func NewAuthHandler(
	s SignupExecutor, l LoginExecutor, lo LogoutExecutor, mp metric.MeterProvider, logger *slog.Logger,
) *AuthHandler {
	logins, err := mp.Meter("auth").Int64Counter(metricLogins,
		metric.WithDescription("Total email and password login attempts"))
	if err != nil {
		otel.Handle(err)
	}
	return &AuthHandler{signup: s, login: l, logout: lo, loginsCounter: logins, logger: logger}
}

func (h *AuthHandler) Signup(w http.ResponseWriter, r *http.Request) {
	var body api.SignupJSONRequestBody
	if err := decodeJSONBody(r, &body); err != nil {
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	in := authuc.SignupInput{Email: string(body.Email), Password: body.Password}
	if body.DisplayName != nil {
		in.DisplayName = *body.DisplayName
	}

	out, err := h.signup.Execute(r.Context(), in)
	if err != nil {
		h.writeAuthError(w, r, err)
		return
	}

	respBody, err := marshalUserResponse(out.User)
	if err != nil {
		h.logger.Error("failed to marshal signup response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	setSessionCookie(w, out.SessionToken.String())
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(respBody)
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var body api.LoginJSONRequestBody
	if err := decodeJSONBody(r, &body); err != nil {
		h.countLogin(r.Context(), "error_validation", "unknown")
		response.WriteError(w, http.StatusBadRequest, errCodeValidation, "Invalid request body")
		return
	}

	out, err := h.login.Execute(r.Context(), authuc.LoginInput{
		Email:    string(body.Email),
		Password: body.Password,
	})
	if err != nil {
		h.countLogin(r.Context(), loginErrorResult(err), "unknown")
		h.writeAuthError(w, r, err)
		return
	}

	if out.Status == authuc.LoginStatusTwoFactorRequired {
		h.writeTwoFactorRequired(w, r, out)
		return
	}
	respBody, err := json.Marshal(loggedInResponseBody{userResponseBody: toUserResponseBody(out.User), Status: out.Status})
	if err != nil {
		h.countLogin(r.Context(), "error_internal", "unknown")
		h.logger.Error("failed to marshal login response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	h.countLogin(r.Context(), string(authuc.LoginStatusLoggedIn), twoFactorStateLabel(out))
	setSessionCookie(w, out.SessionToken.String())
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		h.logger.Warn("logout attempted without session cookie", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}
	if err := h.logout.Execute(r.Context(), session.NewToken(cookie.Value)); err != nil {
		h.logger.Error("failed to execute logout", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHandler) GetMe(w http.ResponseWriter, r *http.Request) {
	u, ok := r.Context().Value(ctxkey.User).(user.User)
	if !ok || u == nil {
		h.logger.Warn("unauthorized access to GET /auth/me", "path", route.Pattern(r))
		response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Authentication required")
		return
	}
	respBody, err := marshalUserResponse(u)
	if err != nil {
		h.logger.Error("failed to marshal me response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

func (h *AuthHandler) writeTwoFactorRequired(w http.ResponseWriter, r *http.Request, out *authuc.LoginOutput) {
	respBody, err := json.Marshal(twoFactorRequiredResponseBody{Status: out.Status})
	if err != nil {
		h.countLogin(r.Context(), "error_internal", "unknown")
		h.logger.Error("failed to marshal login response", "error", err)
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		return
	}
	h.countLogin(r.Context(), string(authuc.LoginStatusTwoFactorRequired), twoFactorStateLabel(out))
	http.SetCookie(w, &http.Cookie{
		Name:     twoFactorCookieName,
		Value:    out.ChallengeToken.String(),
		Path:     "/",
		MaxAge:   twoFactorCookieMaxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(respBody)
}

// loginErrorResult must follow writeAuthError's 400 and 401 branches; a
// login never yields its 409 branch.
func loginErrorResult(err error) string {
	if _, ok := errors.AsType[*domain.ValidationError](err); ok {
		return "error_validation"
	}
	if de, ok := errors.AsType[*domain.DomainError](err); ok &&
		(de.Code() == user.CodeUserNotFound || de.Code() == user.CodePasswordMismatch) {
		return "unauthorized"
	}
	return "error_internal"
}

func twoFactorStateLabel(out *authuc.LoginOutput) string {
	if out.TwoFactorEnabled {
		return "enabled"
	}
	return "disabled"
}

// countLogin records logins_total. twoFactorState is "unknown" for every
// failure: a rejected login never looks up the credential, so that its 401
// cannot depend on two-factor authentication (SPEC-016).
func (h *AuthHandler) countLogin(ctx context.Context, result, twoFactorState string) {
	h.loginsCounter.Add(ctx, 1, metric.WithAttributes(
		attribute.String(labelResult, result),
		attribute.String(labelTwoFactorState, twoFactorState),
		attribute.String(labelSecondFactor, secondFactorNone),
	))
}

func (h *AuthHandler) writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *domain.ValidationError
	var de *domain.DomainError

	switch {
	case errors.As(err, &ve):
		details := make([]response.ErrorDetail, len(ve.Details))
		for i, d := range ve.Details {
			details[i] = response.ErrorDetail{Field: d.Field, Code: d.Code, Message: d.Message}
		}
		response.WriteValidationError(w, details)
	case errors.As(err, &de):
		switch de.Code() {
		case user.CodeEmailTaken:
			response.WriteError(w, http.StatusConflict, errCodeConflict, de.Message())
		case user.CodeUserNotFound, user.CodePasswordMismatch:
			h.logger.Warn("authentication failed", "reason", de.Code(), "path", route.Pattern(r))
			response.WriteError(w, http.StatusUnauthorized, errCodeUnauthorized, "Invalid email or password")
		default:
			h.logger.Error("unexpected domain error in auth handler", "error", err, "path", route.Pattern(r))
			response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
		}
	default:
		h.logger.Error("internal error in auth handler", "error", err, "path", route.Pattern(r))
		response.WriteError(w, http.StatusInternalServerError, errCodeInternal, "Internal server error")
	}
}

func marshalUserResponse(u user.User) ([]byte, error) {
	return json.Marshal(toUserResponseBody(u))
}

func toUserResponseBody(u user.User) userResponseBody {
	return userResponseBody{
		ID:          u.ID(),
		Email:       openapi_types.Email(u.Email()),
		DisplayName: u.DisplayName(),
	}
}

func setSessionCookie(w http.ResponseWriter, sessionID string) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    sessionID,
		Path:     "/",
		MaxAge:   cookieMaxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
}
