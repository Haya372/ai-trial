package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorchallenge"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	twoFactorLoginPath = "/auth/login/two-factor"
	metricChallenges   = "two_factor_challenges_total"
	// secretChallengeToken is a two_factor value that must never appear in logs.
	secretChallengeToken = "s3cr3t-challenge-token"
	resultExpired        = "expired"
	resultCodeMismatch   = "code_mismatch"
	caseEmptyCookie      = "empty cookie"
	codeIncorrectBody    = `{"code":"UNAUTHORIZED","message":"Code is incorrect"}`
)

type stubCompleteTwoFactorLoginExec struct {
	fn func(context.Context, authuc.CompleteTwoFactorLoginInput) (authuc.CompleteTwoFactorLoginOutput, error)
}

func (s *stubCompleteTwoFactorLoginExec) Execute(
	ctx context.Context, in authuc.CompleteTwoFactorLoginInput,
) (authuc.CompleteTwoFactorLoginOutput, error) {
	return s.fn(ctx, in)
}

func failingTwoFactorLogin(
	factor authuc.SecondFactor, err error,
) *stubCompleteTwoFactorLoginExec {
	return &stubCompleteTwoFactorLoginExec{fn: func(
		context.Context, authuc.CompleteTwoFactorLoginInput,
	) (authuc.CompleteTwoFactorLoginOutput, error) {
		return authuc.CompleteTwoFactorLoginOutput{SecondFactor: factor}, err
	}}
}

func mustNotCompleteTwoFactorLogin(t *testing.T) *stubCompleteTwoFactorLoginExec {
	t.Helper()
	return &stubCompleteTwoFactorLoginExec{fn: func(
		context.Context, authuc.CompleteTwoFactorLoginInput,
	) (authuc.CompleteTwoFactorLoginOutput, error) {
		t.Fatal("CompleteTwoFactorLogin Execute() must not be called")
		return authuc.CompleteTwoFactorLoginOutput{}, nil
	}}
}

type twoFactorLoginRequest struct {
	cookie *string
	body   string
}

func serveTwoFactorLogin(
	t *testing.T, exec handler.CompleteTwoFactorLoginExecutor, req twoFactorLoginRequest,
) (*httptest.ResponseRecorder, *sdkmetric.ManualReader, *bytes.Buffer) {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	h := handler.NewTwoFactorLoginHandler(exec, mp, logger)
	r := httptest.NewRequestWithContext(
		context.Background(), http.MethodPost, twoFactorLoginPath, strings.NewReader(req.body),
	)
	if req.cookie != nil {
		r.AddCookie(&http.Cookie{Name: twoFactorCookieName, Value: *req.cookie})
	}
	rec := httptest.NewRecorder()
	h.CompleteLogin(rec, r)
	return rec, reader, logs
}

func withChallengeCookie(body string) twoFactorLoginRequest {
	return twoFactorLoginRequest{cookie: new(secretChallengeToken), body: body}
}

func assertChallengeCounted(t *testing.T, reader *sdkmetric.ManualReader, result string, factor authuc.SecondFactor) {
	t.Helper()
	assertCountedWith(t, reader, metricChallenges,
		attribute.String("result", result), attribute.String("second_factor", string(factor)))
}

// cookiesByName fails on a cookie set twice, which would leave the browser
// with whichever came last.
func cookiesByName(t *testing.T, rec *httptest.ResponseRecorder) map[string]*http.Cookie {
	t.Helper()
	got := map[string]*http.Cookie{}
	for _, c := range rec.Result().Cookies() {
		if _, dup := got[c.Name]; dup {
			t.Fatalf("cookie %s set twice", c.Name)
		}
		got[c.Name] = c
	}
	return got
}

func assertExpiredChallengeCookie(t *testing.T, c *http.Cookie) {
	t.Helper()
	if c == nil {
		t.Fatalf("no %s cookie, want it expired", twoFactorCookieName)
	}
	if c.Value != "" || c.MaxAge >= 0 || c.Path != "/" ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %s, want an expired HttpOnly Secure SameSite=Strict %s on /", c.String(), twoFactorCookieName)
	}
}

func TestTwoFactorLoginHandler_CompleteLogin_authenticatorCode_issuesSessionAndExpiresChallenge(t *testing.T) {
	userID := uuid.New()
	var got authuc.CompleteTwoFactorLoginInput
	exec := &stubCompleteTwoFactorLoginExec{fn: func(
		_ context.Context, in authuc.CompleteTwoFactorLoginInput,
	) (authuc.CompleteTwoFactorLoginOutput, error) {
		got = in
		return authuc.CompleteTwoFactorLoginOutput{
			SecondFactor: authuc.SecondFactorAuthenticator,
			User:         newStubUser(userID, "u@ex.com", "U"),
			SessionToken: session.NewToken("session-token"),
		}, nil
	}}

	rec, reader, _ := serveTwoFactorLogin(t, exec, withChallengeCookie(`{"code":"123456"}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got.Token.String() != secretChallengeToken || got.Code == nil || *got.Code != "123456" || got.RecoveryCode != nil {
		t.Errorf("input = token %q, code %v, recoveryCode %v; want the cookie token and the code only",
			got.Token.String(), got.Code, got.RecoveryCode)
	}
	want := fmt.Sprintf(`{"id":%q,"email":"u@ex.com","displayName":"U"}`, userID)
	if body := strings.TrimSpace(rec.Body.String()); body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
	cookies := cookiesByName(t, rec)
	if s := cookies[testSessionCookieName]; s == nil || s.Value != "session-token" || s.MaxAge != 2592000 ||
		!s.HttpOnly || !s.Secure || s.SameSite != http.SameSiteStrictMode {
		t.Errorf("session cookie = %v, want session-token with Max-Age=2592000; HttpOnly; Secure; SameSite=Strict", s)
	}
	assertExpiredChallengeCookie(t, cookies[twoFactorCookieName])
	assertChallengeCounted(t, reader, "logged_in", authuc.SecondFactorAuthenticator)
}

func TestTwoFactorLoginHandler_CompleteLogin_recoveryCode_returnsRemaining(t *testing.T) {
	remaining := 0
	var got authuc.CompleteTwoFactorLoginInput
	exec := &stubCompleteTwoFactorLoginExec{fn: func(
		_ context.Context, in authuc.CompleteTwoFactorLoginInput,
	) (authuc.CompleteTwoFactorLoginOutput, error) {
		got = in
		return authuc.CompleteTwoFactorLoginOutput{
			SecondFactor:          authuc.SecondFactorRecoveryCode,
			User:                  newStubUser(uuid.New(), "u@ex.com", "U"),
			SessionToken:          session.NewToken("session-token"),
			RecoveryCodeRemaining: &remaining,
		}, nil
	}}

	rec, reader, _ := serveTwoFactorLogin(t, exec, withChallengeCookie(`{"recoveryCode":"abcde-fghjk"}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got.RecoveryCode == nil || *got.RecoveryCode != "abcde-fghjk" || got.Code != nil {
		t.Errorf("input = code %v, recoveryCode %v; want the recovery code only", got.Code, got.RecoveryCode)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	// Zero must still be sent: the SPA asks for a reissue when none is left.
	if v, ok := body["recoveryCodeRemaining"]; !ok || v != float64(0) {
		t.Errorf("recoveryCodeRemaining = %v (present %v), want 0", v, ok)
	}
	assertChallengeCounted(t, reader, "logged_in", authuc.SecondFactorRecoveryCode)
}

func TestTwoFactorLoginHandler_CompleteLogin_rejectedBeforeUseCase(t *testing.T) {
	tests := []struct {
		name       string
		req        twoFactorLoginRequest
		wantStatus int
		wantResult string
	}{
		{caseNoCookie, twoFactorLoginRequest{body: `{"code":"123456"}`}, http.StatusGone, resultExpired},
		{caseEmptyCookie, twoFactorLoginRequest{cookie: new(""), body: `{"code":"123456"}`}, http.StatusGone, resultExpired},
		{"malformed body", withChallengeCookie(`{"code":`), http.StatusBadRequest, resultErrorValidation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, reader, _ := serveTwoFactorLogin(t, mustNotCompleteTwoFactorLogin(t), tt.req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == http.StatusGone {
				assertExpiredChallengeCookie(t, cookiesByName(t, rec)[twoFactorCookieName])
			}
			assertChallengeCounted(t, reader, tt.wantResult, authuc.SecondFactorUnknown)
		})
	}
}

func TestTwoFactorLoginHandler_CompleteLogin_useCaseErrors(t *testing.T) {
	tests := []struct {
		name       string
		factor     authuc.SecondFactor
		err        error
		wantStatus int
		wantBody   string
		wantResult string
		wantFactor authuc.SecondFactor
	}{
		{
			"neither code given", authuc.SecondFactorUnknown,
			&domain.ValidationError{Details: []domain.ValidationDetail{{Code: codeRequired, Message: "m"}}},
			http.StatusBadRequest, `"code":"VALIDATION_ERROR"`, resultErrorValidation, authuc.SecondFactorUnknown,
		},
		{
			"wrong authenticator code", authuc.SecondFactorAuthenticator,
			fmt.Errorf("verify: %w", tfc.ErrTotpCodeMismatch),
			http.StatusUnauthorized, codeIncorrectBody,
			resultCodeMismatch, authuc.SecondFactorAuthenticator,
		},
		{
			"wrong recovery code", authuc.SecondFactorRecoveryCode,
			fmt.Errorf("verify: %w", tfc.ErrRecoveryCodeMismatch),
			http.StatusUnauthorized, codeIncorrectBody,
			resultCodeMismatch, authuc.SecondFactorRecoveryCode,
		},
		{
			caseAccountLocked, authuc.SecondFactorAuthenticator, authuc.ErrAccountLocked,
			http.StatusUnauthorized, codeIncorrectBody,
			resultLocked, authuc.SecondFactorAuthenticator,
		},
		{
			"challenge not found", authuc.SecondFactorAuthenticator,
			fmt.Errorf("lock: %w", twofactorchallenge.ErrTwoFactorChallengeNotFound),
			http.StatusGone, `"code":"GONE"`, resultExpired, authuc.SecondFactorUnknown,
		},
		{
			"challenge expired", authuc.SecondFactorRecoveryCode, twofactorchallenge.ErrTwoFactorChallengeExpired,
			http.StatusGone, `"code":"GONE"`, resultExpired, authuc.SecondFactorUnknown,
		},
		{
			caseUnexpectedFailure, authuc.SecondFactorAuthenticator, errInternal,
			http.StatusInternalServerError, `{"code":"INTERNAL_ERROR","message":"Internal server error"}`,
			resultErrorInternal, authuc.SecondFactorAuthenticator,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, reader, logs := serveTwoFactorLogin(t, failingTwoFactorLogin(tt.factor, tt.err),
				withChallengeCookie(`{"code":"123456"}`))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if body := rec.Body.String(); !strings.Contains(body, tt.wantBody) {
				t.Errorf("body = %s, want it to contain %s", body, tt.wantBody)
			}
			cookies := cookiesByName(t, rec)
			if _, ok := cookies[testSessionCookieName]; ok {
				t.Error("session cookie set on a failure")
			}
			if tt.wantStatus == http.StatusGone {
				assertExpiredChallengeCookie(t, cookies[twoFactorCookieName])
			} else if _, ok := cookies[twoFactorCookieName]; ok {
				// The challenge stays usable until it expires (SPEC-016).
				t.Errorf("%s cookie changed on status %d, want it kept", twoFactorCookieName, rec.Code)
			}
			assertChallengeCounted(t, reader, tt.wantResult, tt.wantFactor)
			if strings.Contains(logs.String(), secretChallengeToken) || strings.Contains(logs.String(), "123456") {
				t.Errorf("token or code leaked into logs:\n%s", logs.String())
			}
		})
	}
}
