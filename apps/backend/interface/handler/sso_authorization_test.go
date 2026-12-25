package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoAuthzRoute    = "/auth/sso/{provider}/authorizations"
	ssoAuthzMockPath = "/auth/sso/mock/authorizations"
	ssoAuthzURL      = "https://idp.example.com/authorize?state=x"
	ssoStateValue    = "plain-state-value"
)

var (
	ssoAuthzClientIP  = netip.MustParseAddr("192.0.2.20")
	errAuthzHandlerDB = errors.New("db down")
)

type stubCreateAuthorizationExec struct {
	fn func(context.Context, ssouc.CreateAuthorizationInput) (ssouc.CreateAuthorizationOutput, error)
}

func (s *stubCreateAuthorizationExec) Execute(
	ctx context.Context, in ssouc.CreateAuthorizationInput,
) (ssouc.CreateAuthorizationOutput, error) {
	return s.fn(ctx, in)
}

func returningAuthzErr(err error) *stubCreateAuthorizationExec {
	return &stubCreateAuthorizationExec{fn: func(
		context.Context, ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		return ssouc.CreateAuthorizationOutput{}, err
	}}
}

func serveCreateAuthorization(
	t *testing.T, exec handler.CreateAuthorizationExecutor, withIP bool,
) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.NewSSOAuthorizationHandler(exec, testLogger)
	r := chi.NewRouter()
	r.Post(ssoAuthzRoute, h.CreateAuthorization)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoAuthzMockPath, nil)
	if withIP {
		req = req.WithContext(context.WithValue(req.Context(), ctxkey.ClientIP, ssoAuthzClientIP))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestSSOAuthorizationHandler_CreateAuthorization_Success_Returns200WithCookie(t *testing.T) {
	var got ssouc.CreateAuthorizationInput
	exec := &stubCreateAuthorizationExec{fn: func(
		_ context.Context, in ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		got = in
		return ssouc.CreateAuthorizationOutput{
			AuthorizationURL: ssoAuthzURL, State: ssoauthorization.NewState(ssoStateValue),
		}, nil
	}}

	rec := serveCreateAuthorization(t, exec, true)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got.Provider != testSSOProvider || got.ClientIP != ssoAuthzClientIP {
		t.Errorf("input = %+v, want provider mock and client IP %s", got, ssoAuthzClientIP)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 || body["authorizationUrl"] != ssoAuthzURL {
		t.Errorf("body = %v, want only authorizationUrl", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v, want exactly sso_state", cookies)
	}
	c := cookies[0]
	if c.Name != ssoStateCookieName || c.Value != ssoStateValue || c.Path != "/" || c.MaxAge != 600 ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie = %+v, want sso_state=%s; Path=/; Max-Age=600; HttpOnly; Secure; SameSite=Lax", c, ssoStateValue)
	}
}

func TestSSOAuthorizationHandler_CreateAuthorization_Errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "unknown provider",
			err:        fmt.Errorf("%w: %q", ssouc.ErrUnknownIdentityProvider, "google"),
			wantStatus: http.StatusBadRequest, wantCode: codeValidationError,
		},
		{
			name:       "idp failed",
			err:        fmt.Errorf("%w: discovery", ssouc.ErrIdentityProviderFailed),
			wantStatus: http.StatusBadGateway, wantCode: "IDP_ERROR",
		},
		{
			name:       "internal",
			err:        errAuthzHandlerDB,
			wantStatus: http.StatusInternalServerError, wantCode: codeInternalError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serveCreateAuthorization(t, returningAuthzErr(tt.err), true)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if code, _ := decodeErrorBody(t, rec); code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Errorf("cookies = %v, want none", rec.Result().Cookies())
			}
		})
	}
}

func TestSSOAuthorizationHandler_CreateAuthorization_LimitExceeded_Returns429WithRetryAfter(t *testing.T) {
	limitErr := &ratelimit.LimitExceededError{RetryAfter: 90500 * time.Millisecond}
	rec := serveCreateAuthorization(t, returningAuthzErr(limitErr), true)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429: %s", rec.Code, rec.Body.String())
	}
	if ra := rec.Header().Get("Retry-After"); ra != "91" {
		t.Errorf("Retry-After = %q, want 91", ra)
	}
	if code, _ := decodeErrorBody(t, rec); code != "TOO_MANY_REQUESTS" {
		t.Errorf("code = %q, want TOO_MANY_REQUESTS", code)
	}
}

func TestSSOAuthorizationHandler_CreateAuthorization_NoClientIP_Returns500WithoutExecuting(t *testing.T) {
	exec := &stubCreateAuthorizationExec{fn: func(
		context.Context, ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		t.Fatal("Execute() must not be called without a client IP")
		return ssouc.CreateAuthorizationOutput{}, nil
	}}

	rec := serveCreateAuthorization(t, exec, false)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != codeInternalError {
		t.Errorf("code = %q, want INTERNAL_ERROR", code)
	}
}

// The callback answers IdP failures with the same message, so the SPA sees one
// IDP_ERROR body whichever endpoint failed.
func TestSSOAuthorizationHandler_CreateAuthorization_IdPFailed_UsesCallbackMessage(t *testing.T) {
	rec := serveCreateAuthorization(t, returningAuthzErr(ssouc.ErrIdentityProviderFailed), true)

	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Message != "Identity provider failed" {
		t.Errorf("message = %q, want %q", body.Message, "Identity provider failed")
	}
}

// --- reauth tests ---

// serveCreateAuthorizationWithBody serves a CreateAuthorization request with a JSON body,
// optional ctxkey.User, and the client IP set.
func serveCreateAuthorizationWithBody(
	t *testing.T,
	exec handler.CreateAuthorizationExecutor,
	body string,
	ctxUser user.User,
) *httptest.ResponseRecorder {
	t.Helper()
	h := handler.NewSSOAuthorizationHandler(exec, testLogger)
	r := chi.NewRouter()
	r.Post(ssoAuthzRoute, h.CreateAuthorization)

	var req *http.Request
	if body != "" {
		req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoAuthzMockPath,
			strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	} else {
		req = httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoAuthzMockPath, nil)
	}
	ctx := context.WithValue(req.Context(), ctxkey.ClientIP, ssoAuthzClientIP)
	if ctxUser != nil {
		ctx = context.WithValue(ctx, ctxkey.User, ctxUser)
	}
	req = req.WithContext(ctx)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

// buildPasswordlessUserForHandler builds a passwordless user for handler tests.
func buildPasswordlessUserForHandler(t *testing.T) user.User {
	t.Helper()
	email, err := user.NewEmail("reauth@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	return user.NewWithoutPassword(uuid.New(), email, "Reauth User")
}

func TestSSOAuthorizationHandler_Reauth_PasswordlessUser_Returns200(t *testing.T) {
	u := buildPasswordlessUserForHandler(t)
	var gotInput ssouc.CreateAuthorizationInput
	exec := &stubCreateAuthorizationExec{fn: func(
		_ context.Context, in ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		gotInput = in
		return ssouc.CreateAuthorizationOutput{
			AuthorizationURL: ssoAuthzURL,
			State:            ssoauthorization.NewState(ssoStateValue),
		}, nil
	}}

	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"reauth"}`, u)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotInput.Purpose != ssoauthorization.PurposeReauth {
		t.Errorf("Purpose = %q, want reauth", gotInput.Purpose)
	}
	if gotInput.User == nil || gotInput.User.ID() != u.ID() {
		t.Errorf("User = %v, want %v", gotInput.User, u.ID())
	}
	cookies := rec.Result().Cookies()
	hasSSOState := false
	for _, c := range cookies {
		if c.Name == ssoStateCookieName {
			hasSSOState = true
		}
	}
	if !hasSSOState {
		t.Errorf("expected sso_state cookie, cookies: %v", cookies)
	}
}

func TestSSOAuthorizationHandler_Reauth_NoSession_Returns401(t *testing.T) {
	exec := &stubCreateAuthorizationExec{fn: func(
		context.Context, ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		t.Fatal("Execute must not be called without a user")
		return ssouc.CreateAuthorizationOutput{}, nil
	}}

	// No ctxkey.User set → 401
	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"reauth"}`, nil)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != codeUnauthorized {
		t.Errorf("code = %q, want UNAUTHORIZED", code)
	}
}

func TestSSOAuthorizationHandler_Reauth_PasswordUser_Returns409PasswordSet(t *testing.T) {
	u := buildPasswordlessUserForHandler(t)
	exec := &stubCreateAuthorizationExec{fn: func(
		_ context.Context, _ ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		return ssouc.CreateAuthorizationOutput{}, ssouc.ErrReauthPasswordSet
	}}

	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"reauth"}`, u)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	code, details := decodeErrorBody(t, rec)
	if code != codeConflict {
		t.Errorf("code = %q, want CONFLICT", code)
	}
	if len(details) == 0 || details[0]["code"] != "PASSWORD_SET" {
		t.Errorf("details = %v, want [{code:PASSWORD_SET}]", details)
	}
}

func TestSSOAuthorizationHandler_Login_Branch_DefaultsToLogin(t *testing.T) {
	var gotPurpose ssoauthorization.Purpose
	exec := &stubCreateAuthorizationExec{fn: func(
		_ context.Context, in ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		gotPurpose = in.Purpose
		return ssouc.CreateAuthorizationOutput{
			AuthorizationURL: ssoAuthzURL,
			State:            ssoauthorization.NewState(ssoStateValue),
		}, nil
	}}

	// Empty body → defaults to login
	rec := serveCreateAuthorizationWithBody(t, exec, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotPurpose != ssoauthorization.PurposeLogin && gotPurpose != "" {
		t.Errorf("Purpose = %q, want login or empty", gotPurpose)
	}
}

func TestSSOAuthorizationHandler_LoginExplicit_DefaultsToLogin(t *testing.T) {
	var gotPurpose ssoauthorization.Purpose
	exec := &stubCreateAuthorizationExec{fn: func(
		_ context.Context, in ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		gotPurpose = in.Purpose
		return ssouc.CreateAuthorizationOutput{
			AuthorizationURL: ssoAuthzURL,
			State:            ssoauthorization.NewState(ssoStateValue),
		}, nil
	}}

	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"login"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotPurpose != ssoauthorization.PurposeLogin {
		t.Errorf("Purpose = %q, want login", gotPurpose)
	}
}

func TestSSOAuthorizationHandler_TrailingDataAfterBody_Returns400(t *testing.T) {
	exec := &stubCreateAuthorizationExec{fn: func(
		context.Context, ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		t.Fatal("Execute must not be called for trailing data")
		return ssouc.CreateAuthorizationOutput{}, nil
	}}

	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"login"}xyz`, nil)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if code, details := decodeErrorBody(t, rec); code != codeValidationError || len(details) != 0 {
		t.Errorf("body = %s, want VALIDATION_ERROR without details", rec.Body.String())
	}
}

func TestSSOAuthorizationHandler_InvalidPurposeValue_Returns400(t *testing.T) {
	exec := &stubCreateAuthorizationExec{fn: func(
		context.Context, ssouc.CreateAuthorizationInput,
	) (ssouc.CreateAuthorizationOutput, error) {
		t.Fatal("Execute must not be called for invalid purpose")
		return ssouc.CreateAuthorizationOutput{}, nil
	}}

	rec := serveCreateAuthorizationWithBody(t, exec, `{"purpose":"xxx"}`, nil)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != codeValidationError {
		t.Errorf("code = %q, want VALIDATION_ERROR", code)
	}
}
