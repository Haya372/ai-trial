package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	twoFactorPath        = "/auth/me/two-factor-authentication"
	disableTwoFactorBody = `{"password": "SecurePass1!", "code": "123456"}`
	metricDisablements   = "two_factor_disablements_total"

	passwordOrCodeMismatchBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
		`{"field":"","code":"PASSWORD_OR_CODE_MISMATCH","message":"Password or code is incorrect"}]}`
	twoFactorNotEnabledBody = `{"code":"CONFLICT","message":"Two-factor authentication is not enabled","details":[` +
		`{"field":"","code":"TWO_FACTOR_NOT_ENABLED","message":"Two-factor authentication is not enabled"}]}`
)

type stubDisableTwoFactorExec struct {
	calls  int
	in     authuc.DisableTwoFactorInput
	factor authuc.SecondFactor
	err    error
}

func (s *stubDisableTwoFactorExec) Execute(
	_ context.Context, in authuc.DisableTwoFactorInput,
) (authuc.SecondFactor, error) {
	s.calls++
	s.in = in
	if s.err != nil {
		return authuc.SecondFactorUnknown, s.err
	}
	return s.factor, nil
}

type disableTwoFactorTest struct {
	exec   *stubDisableTwoFactorExec
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
}

// deleteTwoFactor sends the request with the user and the session in the
// context, the way RequireAuth does.
func deleteTwoFactor(t *testing.T, body string, exec *stubDisableTwoFactorExec) *disableTwoFactorTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	dt := &disableTwoFactorTest{
		exec: exec, reader: reader, user: u,
		sess: sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:  httptest.NewRecorder(),
	}
	ctx := context.WithValue(t.Context(), ctxkey.User, dt.user)
	ctx = context.WithValue(ctx, ctxkey.Session, dt.sess)
	handler.NewTwoFactorHandler(nil, nil, nil, exec, mp, testLogger).DisableTwoFactor(dt.rec,
		httptest.NewRequestWithContext(ctx, http.MethodDelete, twoFactorPath, strings.NewReader(body)))
	return dt
}

// assertDisablementCounted checks that the metric counted the response once
// with result and secondFactor, or not at all when result is empty.
func assertDisablementCounted(t *testing.T, reader *sdkmetric.ManualReader, result, secondFactor string) {
	t.Helper()
	if result == "" {
		assertCountedWith(t, reader, metricDisablements)
		return
	}
	assertCountedWith(t, reader, metricDisablements,
		attribute.String("result", result), attribute.String("second_factor", secondFactor))
}

func assertJSONResponse(t *testing.T, rec *httptest.ResponseRecorder, status int, body string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	assertJSONBody(t, rec, body)
}

func TestTwoFactorHandler_DisableTwoFactor_Success_Returns204AndCountsSecondFactor(t *testing.T) {
	factors := []authuc.SecondFactor{
		authuc.SecondFactorAuthenticator, authuc.SecondFactorRecoveryCode, authuc.SecondFactorPasswordOnly,
	}
	for _, factor := range factors {
		t.Run(string(factor), func(t *testing.T) {
			dt := deleteTwoFactor(t, disableTwoFactorBody, &stubDisableTwoFactorExec{factor: factor})

			if dt.rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want %d", dt.rec.Code, http.StatusNoContent)
			}
			if dt.rec.Body.Len() != 0 {
				t.Errorf("body = %q, want empty", dt.rec.Body.String())
			}
			in := dt.exec.in
			if in.User != dt.user || in.Session != dt.sess || in.Password != testPassword || in.Code != "123456" {
				t.Errorf("input = %+v, want the context's user and session with the body's password and code", in)
			}
			assertDisablementCounted(t, dt.reader, "disabled", string(factor))
		})
	}
}

func TestTwoFactorHandler_DisableTwoFactor_WithoutCode_PassesEmptyCode(t *testing.T) {
	dt := deleteTwoFactor(t, `{"password": "SecurePass1!"}`,
		&stubDisableTwoFactorExec{factor: authuc.SecondFactorPasswordOnly})

	if dt.rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", dt.rec.Code, http.StatusNoContent)
	}
	if dt.exec.in.Code != "" {
		t.Errorf("Code = %q, want empty", dt.exec.in.Code)
	}
}

// The password, the code and the lock all answer the same, so the response
// does not tell which was wrong (SPEC-016).
func TestTwoFactorHandler_DisableTwoFactor_Mismatch_Returns400PasswordOrCodeMismatch(t *testing.T) {
	errs := []error{
		fmt.Errorf("compare password: %w", user.ErrPasswordMismatch),
		authuc.ErrAccountLocked,
		fmt.Errorf("verify: %w", twofactorcredential.ErrTotpCodeMismatch),
		fmt.Errorf("verify: %w", twofactorcredential.ErrRecoveryCodeMismatch),
	}
	for _, err := range errs {
		t.Run(err.Error(), func(t *testing.T) {
			dt := deleteTwoFactor(t, disableTwoFactorBody, &stubDisableTwoFactorExec{err: err})

			assertJSONResponse(t, dt.rec, http.StatusBadRequest, passwordOrCodeMismatchBody)
			assertDisablementCounted(t, dt.reader, "password_or_code_mismatch", "unknown")
		})
	}
}

func TestTwoFactorHandler_DisableTwoFactor_NotEnabled_Returns409(t *testing.T) {
	dt := deleteTwoFactor(t, disableTwoFactorBody, &stubDisableTwoFactorExec{
		err: fmt.Errorf("lock: %w", twofactorcredential.ErrTwoFactorNotEnabled),
	})

	assertJSONResponse(t, dt.rec, http.StatusConflict, twoFactorNotEnabledBody)
	assertDisablementCounted(t, dt.reader, "conflict_not_enabled", "unknown")
}

func TestTwoFactorHandler_DisableTwoFactor_InvalidInput_Returns400(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		err   error
		calls int
	}{
		{"malformed body", `{`, nil, 0},
		{"empty password", `{"password": ""}`, &domain.ValidationError{}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dt := deleteTwoFactor(t, tt.body, &stubDisableTwoFactorExec{err: tt.err})

			if dt.rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d", dt.rec.Code, http.StatusBadRequest)
			}
			if dt.exec.calls != tt.calls {
				t.Errorf("Execute calls = %d, want %d", dt.exec.calls, tt.calls)
			}
			assertDisablementCounted(t, dt.reader, "error_validation", "unknown")
		})
	}
}

// A user who withdrew, or a session deleted after RequireAuth, is answered
// as signed out.
func TestTwoFactorHandler_DisableTwoFactor_SignedOut_Returns401(t *testing.T) {
	for _, err := range []error{user.ErrUserNotFound, session.ErrSessionNotFound} {
		t.Run(err.Error(), func(t *testing.T) {
			dt := deleteTwoFactor(t, disableTwoFactorBody, &stubDisableTwoFactorExec{err: fmt.Errorf("lock: %w", err)})

			assertJSONResponse(t, dt.rec, http.StatusUnauthorized, accountUnauthorizedBody)
			assertDisablementCounted(t, dt.reader, "unauthorized", "unknown")
		})
	}
}

func TestTwoFactorHandler_DisableTwoFactor_InternalError_Returns500(t *testing.T) {
	dt := deleteTwoFactor(t, disableTwoFactorBody, &stubDisableTwoFactorExec{err: errInternal})

	assertJSONResponse(t, dt.rec, http.StatusInternalServerError, accountInternalBody)
	assertDisablementCounted(t, dt.reader, "error_internal", "unknown")
}

func TestTwoFactorHandler_DisableTwoFactor_NoSession_Returns401WithoutCounting(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubDisableTwoFactorExec{}
	rec := httptest.NewRecorder()

	handler.NewTwoFactorHandler(nil, nil, nil, exec, mp, testLogger).DisableTwoFactor(rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodDelete, twoFactorPath,
			strings.NewReader(disableTwoFactorBody)))

	assertJSONResponse(t, rec, http.StatusUnauthorized, accountUnauthorizedBody)
	if exec.calls != 0 {
		t.Errorf("Execute calls = %d, want 0", exec.calls)
	}
	assertDisablementCounted(t, reader, "", "")
}
