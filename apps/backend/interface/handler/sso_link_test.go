package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/domain/useridentity"
	api "github.com/Haya372/ai-trial/backend/interface/api/generated"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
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

type stubLinkIdentityExec struct {
	fn func(context.Context, ssouc.LinkIdentityInput) (ssouc.LinkIdentityOutput, error)
}

func (s *stubLinkIdentityExec) Execute(
	ctx context.Context, in ssouc.LinkIdentityInput,
) (ssouc.LinkIdentityOutput, error) {
	return s.fn(ctx, in)
}

func mustNotLinkIdentity(t *testing.T) *stubLinkIdentityExec {
	t.Helper()
	return &stubLinkIdentityExec{fn: func(context.Context, ssouc.LinkIdentityInput) (ssouc.LinkIdentityOutput, error) {
		t.Fatal("LinkIdentity Execute() must not be called")
		return ssouc.LinkIdentityOutput{}, nil
	}}
}

// newSSOLinkTestMeter returns a ManualReader-backed meter provider for handler
// tests that want to assert on metric values.
func newSSOLinkTestMeter(t *testing.T) (*sdkmetric.ManualReader, *sdkmetric.MeterProvider) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() {
		if err := mp.Shutdown(context.Background()); err != nil {
			t.Errorf("mp.Shutdown: %v", err)
		}
	})
	return reader, mp
}

// newSSOLinkHandler creates the handler under test with no-op telemetry.
// Tests that need to assert on metrics should build the handler directly.
func newSSOLinkHandler(
	t *testing.T,
	g handler.GetCurrentLinkExecutor,
	c handler.CancelLinkExecutor,
	l handler.LinkIdentityExecutor,
) *handler.SSOLinkHandler {
	t.Helper()
	_, mp := newSSOLinkTestMeter(t)
	return handler.NewSSOLinkHandler(g, c, l, mp, testLogger)
}

// completeLinkRequest builds a POST to /auth/sso/links/current with optional
// sso_link cookie and JSON body.
func completeLinkRequest(t *testing.T, cookieValue string, withCookie bool, body io.Reader) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, ssoLinkPath, body)
	req.Header.Set("Content-Type", "application/json")
	if withCookie {
		req.AddCookie(&http.Cookie{Name: ssoLinkCookieName, Value: cookieValue})
	}
	return req
}

func completeLinkBody(t *testing.T, password string) io.Reader {
	t.Helper()
	b, err := json.Marshal(map[string]string{fieldPassword: password})
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	return bytes.NewReader(b)
}

func assertCompletionsCounter(
	t *testing.T,
	reader *sdkmetric.ManualReader,
	wantProvider, wantResult string,
) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "sso_link_completions_total" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("unexpected metric type %T", m.Data)
			}
			for _, dp := range sum.DataPoints {
				var provider, result string
				for _, a := range dp.Attributes.ToSlice() {
					switch a.Key {
					case attribute.Key("provider"):
						provider = a.Value.AsString()
					case attribute.Key("result"):
						result = a.Value.AsString()
					}
				}
				if provider == wantProvider && result == wantResult {
					if dp.Value != 1 {
						t.Errorf("counter value = %d, want 1", dp.Value)
					}
					return
				}
			}
			t.Errorf("no data point with provider=%q result=%q; got %+v", wantProvider, wantResult, sum.DataPoints)
			return
		}
	}
	t.Error("sso_link_completions_total metric not found")
}

func ssoLinkRequest(t *testing.T, method, cookieValue string, withCookie bool) *http.Request {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, ssoLinkPath, nil)
	if withCookie {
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

func TestSSOLinkHandler_GetCurrentLink_valid_returns200WithEmailAndTwoFactorEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("twoFactorEnabled=%v", enabled), func(t *testing.T) {
			var got ssolinkrequest.Token
			exec := &stubGetCurrentLinkExec{fn: func(
				_ context.Context, token ssolinkrequest.Token,
			) (ssouc.GetCurrentLinkOutput, error) {
				got = token
				return ssouc.GetCurrentLinkOutput{Email: user.Email(testAliceEmail), TwoFactorEnabled: enabled}, nil
			}}
			h := newSSOLinkHandler(t, exec, mustNotCancelLink(t), mustNotLinkIdentity(t))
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
			if len(body) != 2 || body[fieldEmail] != testAliceEmail || body["twoFactorEnabled"] != enabled {
				t.Errorf("body = %v, want only email alice@example.com and twoFactorEnabled %v", body, enabled)
			}
			if got.String() != secretLinkToken {
				t.Errorf("Execute() token = %q, want the cookie value", got.String())
			}
		})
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
			h := newSSOLinkHandler(t, mustNotGetCurrentLink(t), mustNotCancelLink(t), mustNotLinkIdentity(t))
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
			h := newSSOLinkHandler(t, exec, mustNotCancelLink(t), mustNotLinkIdentity(t))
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
	_, mp := newSSOLinkTestMeter(t)
	h := handler.NewSSOLinkHandler(exec, mustNotCancelLink(t), mustNotLinkIdentity(t), mp, logger)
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
	h := newSSOLinkHandler(t, mustNotGetCurrentLink(t), exec, mustNotLinkIdentity(t))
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
			h := newSSOLinkHandler(t, mustNotGetCurrentLink(t), mustNotCancelLink(t), mustNotLinkIdentity(t))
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
	_, mp2 := newSSOLinkTestMeter(t)
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), exec, mustNotLinkIdentity(t), mp2, logger)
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

// --- CompleteLink tests ---

const (
	testLinkProvider = "test-provider"
	testLinkUserID   = "11111111-1111-1111-1111-111111111111"
)

func newCompleteLinkSuccessOutput(t *testing.T) ssouc.LinkIdentityOutput {
	t.Helper()
	u, err := user.Restore(user.RestoreParams{
		ID:          uuid.MustParse(testLinkUserID),
		Email:       user.Email("alice@example.com"),
		DisplayName: "Alice",
	})
	if err != nil {
		t.Fatalf("Restore user: %v", err)
	}
	token := session.NewToken("plain-session-token")
	return ssouc.LinkIdentityOutput{
		Provider: testLinkProvider,
		Auth:     &authuc.AuthOutput{User: u, SessionToken: token},
	}
}

func TestSSOLinkHandler_CompleteLink_success_returns200WithSessionAndExpiresCookie(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	successOut := newCompleteLinkSuccessOutput(t)
	exec := &stubLinkIdentityExec{fn: func(
		_ context.Context, in ssouc.LinkIdentityInput,
	) (ssouc.LinkIdentityOutput, error) {
		if in.Token.String() != secretLinkToken {
			t.Errorf("token = %q, want %q", in.Token.String(), secretLinkToken)
		}
		if in.Password != testPassword {
			t.Errorf("password = %q, want %q", in.Password, testPassword)
		}
		return successOut, nil
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["id"] == nil || body["email"] == nil || body["displayName"] == nil {
		t.Errorf("body missing user fields: %v", body)
	}
	// session_id cookie must be set
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Error("expected session_id cookie")
	}
	// sso_link cookie must be expired
	assertSSOLinkCookieCleared(t, rec)
	// metric
	assertCompletionsCounter(t, reader, testLinkProvider, "linked")
}

func TestSSOLinkHandler_CompleteLink_noCookie_returns410ClearingCookieWithMetric(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), mustNotLinkIdentity(t), mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, "", false, completeLinkBody(t, testPassword)))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
	assertCompletionsCounter(t, reader, "unknown", "expired")
}

func TestSSOLinkHandler_CompleteLink_invalidJSON_returns400WithMetric(t *testing.T) {
	for name, body := range map[string]string{
		caseNotJSON:      "not-json",
		caseTrailingData: `{"password":"` + testPassword + `"}xyz`,
	} {
		t.Run(name, func(t *testing.T) {
			reader, mp := newSSOLinkTestMeter(t)
			exec := &stubLinkIdentityExec{fn: func(
				context.Context, ssouc.LinkIdentityInput,
			) (ssouc.LinkIdentityOutput, error) {
				t.Fatal("Execute must not be called on invalid JSON")
				return ssouc.LinkIdentityOutput{}, nil
			}}
			h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
			rec := httptest.NewRecorder()

			h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, strings.NewReader(body)))

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
			assertCompletionsCounter(t, reader, "unknown", "error_validation")
		})
	}
}

func TestSSOLinkHandler_CompleteLink_validationError_returns400WithMetric(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubLinkIdentityExec{fn: func(
		_ context.Context, _ ssouc.LinkIdentityInput,
	) (ssouc.LinkIdentityOutput, error) {
		return ssouc.LinkIdentityOutput{}, &domain.ValidationError{
			Details: []domain.ValidationDetail{{Field: "password", Code: codeRequired, Message: "required"}},
		}
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, "")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	assertCompletionsCounter(t, reader, "unknown", "error_validation")
}

func TestSSOLinkHandler_CompleteLink_linkExpiredOrNotFound_returns410ClearingCookieWithMetric(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		provider string
	}{
		{"not found", ssolinkrequest.ErrSSOLinkRequestNotFound, "unknown"},
		{"expired with provider", ssolinkrequest.ErrSSOLinkRequestExpired, testLinkProvider},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader, mp := newSSOLinkTestMeter(t)
			exec := &stubLinkIdentityExec{fn: func(
				_ context.Context, _ ssouc.LinkIdentityInput,
			) (ssouc.LinkIdentityOutput, error) {
				return ssouc.LinkIdentityOutput{Provider: tc.provider}, tc.err
			}}
			h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
			rec := httptest.NewRecorder()

			h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

			assertGoneBody(t, rec)
			assertSSOLinkCookieCleared(t, rec)
			assertCompletionsCounter(t, reader, tc.provider, "expired")
		})
	}
}

func TestSSOLinkHandler_CompleteLink_identityConflict_returns409WithMetric(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubLinkIdentityExec{fn: func(
		_ context.Context, _ ssouc.LinkIdentityInput,
	) (ssouc.LinkIdentityOutput, error) {
		return ssouc.LinkIdentityOutput{Provider: testLinkProvider}, useridentity.ErrIdentityAlreadyLinked
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code    string           `json:"code"`
		Details []map[string]any `json:"details"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != "CONFLICT" {
		t.Errorf("code = %q, want CONFLICT", body.Code)
	}
	// ADR-013 requires field, code and message on every detail; this
	// conflict is not about a request field, so field is empty.
	if len(body.Details) != 1 {
		t.Fatalf("details = %v, want exactly one", body.Details)
	}
	d := body.Details[0]
	if d["code"] != codeSSOEmailAnotherMethod || d["field"] != "" {
		t.Errorf("detail = %v, want code SSO_EMAIL_ANOTHER_METHOD with empty field", d)
	}
	if msg, _ := d["message"].(string); msg == "" {
		t.Errorf("detail message = %v, want a predefined message (ADR-013)", d["message"])
	}
	assertCompletionsCounter(t, reader, testLinkProvider, "conflict")
}

func TestSSOLinkHandler_CompleteLink_internalError_returns500WithMetric(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubLinkIdentityExec{fn: func(
		_ context.Context, _ ssouc.LinkIdentityInput,
	) (ssouc.LinkIdentityOutput, error) {
		return ssouc.LinkIdentityOutput{Provider: testLinkProvider}, errInternal
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	assertCompletionsCounter(t, reader, testLinkProvider, "error_internal")
}

func TestSSOLinkHandler_CompleteLink_code_passedToUsecase(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantCode string
	}{
		{name: "present", body: `{"password":"SecurePass1!","code":"123456"}`, wantCode: "123456"},
		{name: "absent", body: `{"password":"SecurePass1!"}`, wantCode: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got ssouc.LinkIdentityInput
			exec := &stubLinkIdentityExec{fn: func(
				_ context.Context, in ssouc.LinkIdentityInput,
			) (ssouc.LinkIdentityOutput, error) {
				got = in
				return newCompleteLinkSuccessOutput(t), nil
			}}
			h := newSSOLinkHandler(t, mustNotGetCurrentLink(t), mustNotCancelLink(t), exec)
			rec := httptest.NewRecorder()

			h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, strings.NewReader(tt.body)))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
			}
			if got.Code != tt.wantCode || got.Password != testPassword {
				t.Errorf("input code, password = %q, %q, want %q, %q", got.Code, got.Password, tt.wantCode, testPassword)
			}
		})
	}
}

func TestSSOLinkHandler_CompleteLink_twoFactorRequired_returns400WithDetailAndMetric(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubLinkIdentityExec{fn: func(
		context.Context, ssouc.LinkIdentityInput,
	) (ssouc.LinkIdentityOutput, error) {
		return ssouc.LinkIdentityOutput{Provider: testLinkProvider}, ssouc.ErrLinkTwoFactorRequired
	}}
	h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
	rec := httptest.NewRecorder()

	h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	want := `{"code":"VALIDATION_ERROR","message":"Validation failed",` +
		`"details":[{"field":"code","code":"` + string(api.ValidationErrorDetailCodeTWOFACTORREQUIRED) +
		`","message":"Authenticator code is required"}]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Errorf("body = %s\nwant %s", got, want)
	}
	// The link request stays usable so the page can ask for the code.
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoLinkCookieName {
			t.Errorf("sso_link cookie must not be touched, got %+v", c)
		}
	}
	assertCompletionsCounter(t, reader, testLinkProvider, "two_factor_required")
}

const (
	resultPasswordMismatch = "password_mismatch"
	resultLocked           = "locked"
)

// The wrong password, the wrong code and the lock all get the same 401 body
// so a caller cannot tell which factor was wrong (SPEC-016).
func TestSSOLinkHandler_CompleteLink_rejections_return401WithSameBodyAndMetric(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantResult string
	}{
		{name: "wrong password", err: user.ErrPasswordMismatch, wantResult: resultPasswordMismatch},
		{name: "wrong code", err: tfc.ErrTotpCodeMismatch, wantResult: resultPasswordMismatch},
		{name: "account locked", err: ssouc.ErrLinkAccountLocked, wantResult: resultLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader, mp := newSSOLinkTestMeter(t)
			exec := &stubLinkIdentityExec{fn: func(
				context.Context, ssouc.LinkIdentityInput,
			) (ssouc.LinkIdentityOutput, error) {
				return ssouc.LinkIdentityOutput{Provider: testLinkProvider}, tt.err
			}}
			h := handler.NewSSOLinkHandler(mustNotGetCurrentLink(t), mustNotCancelLink(t), exec, mp, testLogger)
			rec := httptest.NewRecorder()

			h.CompleteLink(rec, completeLinkRequest(t, secretLinkToken, true, completeLinkBody(t, testPassword)))

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			want := `{"code":"UNAUTHORIZED","message":"Invalid password or code"}`
			if got := strings.TrimSpace(rec.Body.String()); got != want {
				t.Errorf("body = %s\nwant %s", got, want)
			}
			assertCompletionsCounter(t, reader, testLinkProvider, tt.wantResult)
		})
	}
}
