package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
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
	if c.Name != "sso_state" || c.Value != ssoStateValue || c.Path != "/" || c.MaxAge != 600 ||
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
