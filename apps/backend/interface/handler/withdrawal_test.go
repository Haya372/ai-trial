package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const withdrawalMetric = "account_withdrawals_total"

type stubWithdrawAccountExec struct {
	calls int
	in    authuc.WithdrawAccountInput
	err   error
}

func (s *stubWithdrawAccountExec) Execute(_ context.Context, in authuc.WithdrawAccountInput) error {
	s.calls++
	s.in = in
	return s.err
}

type withdrawalTest struct {
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
	logs   string
}

// deleteWithdrawAccount serves the request with a context prepared the way
// RequireAuth does, with the user and the session in it.
func deleteWithdrawAccount(t *testing.T, exec *stubWithdrawAccountExec) *withdrawalTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	wt := &withdrawalTest{
		reader: reader,
		user:   u,
		sess:   session.New(uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:    httptest.NewRecorder(),
	}
	ctx := context.WithValue(t.Context(), ctxkey.User, wt.user)
	ctx = context.WithValue(ctx, ctxkey.Session, wt.sess)
	handler.NewWithdrawalHandler(exec, mp, logger).WithdrawAccount(wt.rec,
		httptest.NewRequestWithContext(ctx, http.MethodDelete, "/auth/me", nil))
	wt.logs = logs.String()
	return wt
}

// assertWithdrawalCounted checks that the response was counted once with
// result, or not at all when result is empty.
func assertWithdrawalCounted(t *testing.T, reader *sdkmetric.ManualReader, result string) {
	t.Helper()
	assertCountedOnce(t, reader, withdrawalMetric, result)
}

func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d: %s", rec.Code, wantStatus, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != wantCode {
		t.Errorf("code = %q, want %q", body.Code, wantCode)
	}
}

func TestWithdrawalHandler_WithdrawAccount_withdrawn_returns204AndExpiresCookie(t *testing.T) {
	exec := &stubWithdrawAccountExec{}
	wt := deleteWithdrawAccount(t, exec)

	if wt.rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204: %s", wt.rec.Code, wt.rec.Body.String())
	}
	want := authuc.WithdrawAccountInput{User: wt.user, Session: wt.sess}
	if exec.in != want {
		t.Errorf("input = %+v, want %+v", exec.in, want)
	}
	cookies := wt.rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v, want one", cookies)
	}
	c := cookies[0]
	if c.Name != testSessionCookieName || c.Value != "" || c.MaxAge >= 0 || c.Path != "/" ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v, want an expired HttpOnly Secure SameSite=Strict session_id on /", c)
	}
	assertWithdrawalCounted(t, wt.reader, "withdrawn")
}

func TestWithdrawalHandler_WithdrawAccount_errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantResult string
	}{
		{"reauth required", fmt.Errorf("check session: %w", authuc.ErrReauthRequired),
			http.StatusForbidden, "REAUTH_REQUIRED", resultReauthRequired},
		{"internal", errInternal, http.StatusInternalServerError, codeInternalError, "error_internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wt := deleteWithdrawAccount(t, &stubWithdrawAccountExec{err: tt.err})

			assertErrorCode(t, wt.rec, tt.wantStatus, tt.wantCode)
			if got := wt.rec.Header().Values("Set-Cookie"); len(got) != 0 {
				t.Errorf("Set-Cookie = %v, want none (the account is kept)", got)
			}
			assertWithdrawalCounted(t, wt.reader, tt.wantResult)
		})
	}
}

func TestWithdrawalHandler_WithdrawAccount_internalError_logsUser(t *testing.T) {
	wt := deleteWithdrawAccount(t, &stubWithdrawAccountExec{err: errInternal})

	if !strings.Contains(wt.logs, wt.user.ID().String()) {
		t.Errorf("logs = %s, want the user ID", wt.logs)
	}
}

// The 401s RequireAuth answers are not counted, so the handler's own 401 is
// not counted either, to keep the metric consistent.
func TestWithdrawalHandler_WithdrawAccount_noSession_returns401(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubWithdrawAccountExec{}
	rec := httptest.NewRecorder()
	handler.NewWithdrawalHandler(exec, mp, testLogger).WithdrawAccount(rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/auth/me", nil))

	assertErrorCode(t, rec, http.StatusUnauthorized, "UNAUTHORIZED")
	if exec.calls != 0 {
		t.Errorf("Execute calls = %d, want 0", exec.calls)
	}
	assertWithdrawalCounted(t, reader, "")
}

// A session deleted by a password change on another device is answered as
// signed out, without the expiring cookie, like RequireAuth answers it
// (SPEC-014). The 401 is not counted, like one RequireAuth answers.
func TestWithdrawalHandler_WithdrawAccount_sessionDeleted_returns401(t *testing.T) {
	wt := deleteWithdrawAccount(t, &stubWithdrawAccountExec{
		err: fmt.Errorf("check session: %w", session.ErrSessionNotFound),
	})

	if wt.rec.Code != http.StatusUnauthorized || strings.TrimSpace(wt.rec.Body.String()) != accountUnauthorizedBody {
		t.Errorf("response = %d %s, want 401 %s", wt.rec.Code, wt.rec.Body.String(), accountUnauthorizedBody)
	}
	if got := wt.rec.Header().Values("Set-Cookie"); len(got) != 0 {
		t.Errorf("Set-Cookie = %v, want none", got)
	}
	if !strings.Contains(wt.logs, reasonSessionNotFound) {
		t.Errorf("logs = %s, want reason %s", wt.logs, reasonSessionNotFound)
	}
	assertWithdrawalCounted(t, wt.reader, "")
}
