package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	ssoLinkPath       = "/auth/sso/links/current"
	ssoLinkCookieName = "sso_link"
	// secretLinkToken is an sso_link value that must never appear in logs.
	secretLinkToken = "s3cr3t-link-token-value"
	caseNoCookie    = "no cookie"
)

type stubGetCurrentLinkExec struct {
	fn func(context.Context, ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error)
}

func (s *stubGetCurrentLinkExec) Execute(
	ctx context.Context, token ssolinkrequest.Token,
) (ssouc.GetCurrentLinkOutput, error) {
	return s.fn(ctx, token)
}

type stubCancelLinkExec struct {
	fn func(context.Context, ssolinkrequest.Token) error
}

func (s *stubCancelLinkExec) Execute(ctx context.Context, token ssolinkrequest.Token) error {
	return s.fn(ctx, token)
}

func mustNotGetCurrentLink(t *testing.T) *stubGetCurrentLinkExec {
	t.Helper()
	return &stubGetCurrentLinkExec{fn: func(context.Context, ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error) {
		t.Fatal("GetCurrentLink Execute() must not be called")
		return ssouc.GetCurrentLinkOutput{}, nil
	}}
}

func mustNotCancelLink(t *testing.T) *stubCancelLinkExec {
	t.Helper()
	return &stubCancelLinkExec{fn: func(context.Context, ssolinkrequest.Token) error {
		t.Fatal("CancelLink Execute() must not be called")
		return nil
	}}
}

func ssoLinkRequest(t *testing.T, method, cookieValue string, withCookie bool) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, ssoLinkPath, nil)
	if withCookie {
		//nolint:gosec // a request cookie in a test; Secure/HttpOnly do not apply
		req.AddCookie(&http.Cookie{Name: ssoLinkCookieName, Value: cookieValue})
	}
	return req
}

func assertGoneBody(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != codeGone {
		t.Errorf("code = %q, want %q", body.Code, codeGone)
	}
}

func assertSSOLinkCookieCleared(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name != ssoLinkCookieName {
			continue
		}
		if c.Value != "" || c.MaxAge >= 0 || c.Path != "/" || !c.HttpOnly || !c.Secure ||
			c.SameSite != http.SameSiteLaxMode {
			t.Errorf("sso_link cookie = %+v, want an expired HttpOnly Secure SameSite=Lax cookie at /", c)
		}
		return
	}
	t.Fatal("expected Set-Cookie for sso_link")
}

func TestSSOLinkHandler_GetCurrentLink_valid_returns200WithEmail(t *testing.T) {
	var got ssolinkrequest.Token
	exec := &stubGetCurrentLinkExec{fn: func(
		_ context.Context, token ssolinkrequest.Token,
	) (ssouc.GetCurrentLinkOutput, error) {
		got = token
		return ssouc.GetCurrentLinkOutput{Email: user.Email("alice@example.com")}, nil
	}}
	h := handler.NewSSOLinkHandler(exec, mustNotCancelLink(t), testLogger)
	rec := httptest.NewRecorder()

	h.GetCurrentLink(rec, ssoLinkRequest(t, http.MethodGet, secretLinkToken, true))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 || body[fieldEmail] != "alice@example.com" {
		t.Errorf("body = %v, want only email alice@example.com", body)
	}
	if got.String() != secretLinkToken {
		t.Errorf("Execute() token = %q, want the cookie value", got.String())
	}
}

func TestSSOLinkHandler_GetCurrentLink_missingOrEmptyCookie_returns410ClearingCookieWithoutExecute(t *testing.T) {
	tests := []struct {
		name       string
		withCookie bool
	}{
		{caseNoCookie, false},
		{"empty cookie", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), testLogger)
			rec := httptest.NewRecorder()

			h.GetCurrentLink(rec, ssoLinkRequest(t, http.MethodGet, "", tt.withCookie))

			assertGoneBody(t, rec)
			assertSSOLinkCookieCleared(t, rec)
		})
	}
}

func TestSSOLinkHandler_GetCurrentLink_notFoundOrExpired_returns410ClearingCookie(t *testing.T) {
	for _, domainErr := range []error{
		ssolinkrequest.ErrSSOLinkRequestNotFound,
		ssolinkrequest.ErrSSOLinkRequestExpired,
	} {
		t.Run(domainErr.Error(), func(t *testing.T) {
			exec := &stubGetCurrentLinkExec{fn: func(context.Context, ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error) {
				return ssouc.GetCurrentLinkOutput{}, domainErr
			}}
			h := handler.NewSSOLinkHandler(exec, mustNotCancelLink(t), testLogger)
			rec := httptest.NewRecorder()

			h.GetCurrentLink(rec, ssoLinkRequest(t, http.MethodGet, secretLinkToken, true))

			assertGoneBody(t, rec)
			assertSSOLinkCookieCleared(t, rec)
		})
	}
}

func TestSSOLinkHandler_GetCurrentLink_internalError_returns500KeepingCookieWithoutLoggingToken(t *testing.T) {
	exec := &stubGetCurrentLinkExec{fn: func(context.Context, ssolinkrequest.Token) (ssouc.GetCurrentLinkOutput, error) {
		return ssouc.GetCurrentLinkOutput{}, errInternal
	}}
	logger, logs := newBufferLogger()
	h := handler.NewSSOLinkHandler(exec, mustNotCancelLink(t), logger)
	rec := httptest.NewRecorder()

	h.GetCurrentLink(rec, ssoLinkRequest(t, http.MethodGet, secretLinkToken, true))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoLinkCookieName {
			t.Errorf("sso_link cookie = %+v, want none so a transient failure keeps the link token", c)
		}
	}
	assertLinkTokenNotLogged(t, logs)
}

func TestSSOLinkHandler_CancelLink_withCookie_executesAndReturns204ClearingCookie(t *testing.T) {
	var got ssolinkrequest.Token
	exec := &stubCancelLinkExec{fn: func(_ context.Context, token ssolinkrequest.Token) error {
		got = token
		return nil
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), exec, testLogger)
	rec := httptest.NewRecorder()

	h.CancelLink(rec, ssoLinkRequest(t, http.MethodDelete, secretLinkToken, true))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
	}
	if got.String() != secretLinkToken {
		t.Errorf("Execute() token = %q, want the cookie value", got.String())
	}
	assertSSOLinkCookieCleared(t, rec)
}

func TestSSOLinkHandler_CancelLink_missingOrEmptyCookie_returns204ClearingCookieWithoutExecute(t *testing.T) {
	tests := []struct {
		name       string
		withCookie bool
	}{
		{caseNoCookie, false},
		{"empty cookie", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), testLogger)
			rec := httptest.NewRecorder()

			h.CancelLink(rec, ssoLinkRequest(t, http.MethodDelete, "", tt.withCookie))

			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204", rec.Code)
			}
			assertSSOLinkCookieCleared(t, rec)
		})
	}
}

func TestSSOLinkHandler_CancelLink_internalError_returns500ClearingCookieWithoutLoggingToken(t *testing.T) {
	exec := &stubCancelLinkExec{fn: func(context.Context, ssolinkrequest.Token) error {
		return errInternal
	}}
	logger, logs := newBufferLogger()
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), exec, logger)
	rec := httptest.NewRecorder()

	h.CancelLink(rec, ssoLinkRequest(t, http.MethodDelete, secretLinkToken, true))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	assertSSOLinkCookieCleared(t, rec)
	assertLinkTokenNotLogged(t, logs)
}

func assertLinkTokenNotLogged(t *testing.T, logs *bytes.Buffer) {
	t.Helper()
	if logs.Len() == 0 {
		t.Fatal("expected the handler to log something")
	}
	if strings.Contains(logs.String(), secretLinkToken) {
		t.Fatalf("link token leaked into logs:\n%s", logs.String())
	}
}
