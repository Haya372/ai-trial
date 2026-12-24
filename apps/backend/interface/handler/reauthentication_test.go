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
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const reauthPath = "/auth/me/reauthentications"

type stubReauthenticatePasswordExec struct {
	calls int
	in    authuc.ReauthenticatePasswordInput
	err   error
}

func (s *stubReauthenticatePasswordExec) Execute(_ context.Context, in authuc.ReauthenticatePasswordInput) error {
	s.calls++
	s.in = in
	return s.err
}

type reauthTest struct {
	exec   *stubReauthenticatePasswordExec
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
}

// postReauthentication calls the handler the way RequireAuth does, with the
// user and the session in the context.
func postReauthentication(t *testing.T, body string, err error) *reauthTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	rt := &reauthTest{
		exec:   &stubReauthenticatePasswordExec{err: err},
		reader: reader,
		user:   u,
		sess:   sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:    httptest.NewRecorder(),
	}
	ctx := context.WithValue(t.Context(), ctxkey.User, rt.user)
	ctx = context.WithValue(ctx, ctxkey.Session, rt.sess)
	handler.NewReauthenticationHandler(rt.exec, mp, testLogger).ReauthenticateWithPassword(
		rt.rec, httptest.NewRequestWithContext(ctx, http.MethodPost, reauthPath, strings.NewReader(body)))
	return rt
}

// assertReauthCounted checks that the response was counted once with result,
// or not at all when result is empty.
func assertReauthCounted(t *testing.T, reader *sdkmetric.ManualReader, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var got []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "reauthentications_total" {
				got = append(got, sum.DataPoints...)
			}
		}
	}
	if result == "" {
		if len(got) != 0 {
			t.Errorf("data points = %+v, want none", got)
		}
		return
	}
	if len(got) != 1 {
		t.Fatalf("data points = %+v, want one", got)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("method", "password"), attribute.String("result", result)),
		Value:      1,
	}, got[0], metricdatatest.IgnoreTimestamp())
}

const reauthBody = `{"password": "SecurePass1!"}`

func TestReauthenticationHandler_ReauthenticateWithPassword_success_returns204(t *testing.T) {
	rt := postReauthentication(t, reauthBody, nil)

	if rt.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", rt.rec.Code, rt.rec.Body.String())
	}
	if rt.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", rt.rec.Body.String())
	}
	want := authuc.ReauthenticatePasswordInput{User: rt.user, Session: rt.sess, Password: testPassword}
	if rt.exec.in != want {
		t.Errorf("input = %+v, want %+v", rt.exec.in, want)
	}
	assertReauthCounted(t, rt.reader, "success")
}

func TestReauthenticationHandler_ReauthenticateWithPassword_errors(t *testing.T) {
	const (
		mismatchBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
			`{"field":"password","code":"PASSWORD_MISMATCH","message":"Password is incorrect"}]}`
		unauthorizedBody = `{"code":"UNAUTHORIZED","message":"Authentication required"}`
		internalBody     = `{"code":"INTERNAL_ERROR","message":"Internal server error"}`
	)
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{"empty password", &domain.ValidationError{}, http.StatusBadRequest,
			validationFailedBody, resultErrorValidation},
		{caseWrongPassword, fmt.Errorf("compare: %w", user.ErrPasswordMismatch), http.StatusBadRequest,
			mismatchBody, "password_mismatch"},
		{caseAccountLocked, authuc.ErrAccountLocked, http.StatusBadRequest, mismatchBody, "locked"},
		{caseNoPassword, user.ErrPasswordNotSet, http.StatusConflict,
			`{"code":"CONFLICT","message":"Account has no password","details":[` +
				`{"field":"","code":"PASSWORD_NOT_SET","message":"Account has no password"}]}`, "password_not_set"},
		{caseUserDeleted, user.ErrUserNotFound, http.StatusUnauthorized, unauthorizedBody, ""},
		{caseSessionDeleted, session.ErrSessionNotFound, http.StatusUnauthorized, unauthorizedBody, ""},
		{caseUnmappedDomainError, user.ErrEmailTaken, http.StatusInternalServerError, internalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError, internalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := postReauthentication(t, reauthBody, tt.err)

			if rt.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rt.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(rt.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertReauthCounted(t, rt.reader, tt.wantResult)
		})
	}
}

func TestReauthenticationHandler_ReauthenticateWithPassword_invalidJSON_returns400WithoutExecute(t *testing.T) {
	rt := postReauthentication(t, "not json", nil)

	if rt.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rt.rec.Code)
	}
	if rt.exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", rt.exec.calls)
	}
	assertReauthCounted(t, rt.reader, resultErrorValidation)
}

func TestReauthenticationHandler_ReauthenticateWithPassword_notAuthenticated_returns401(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubReauthenticatePasswordExec{}
	rec := httptest.NewRecorder()
	handler.NewReauthenticationHandler(exec, mp, testLogger).ReauthenticateWithPassword(
		rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, reauthPath, strings.NewReader(reauthBody)))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", exec.calls)
	}
	assertReauthCounted(t, reader, "")
}

func TestReauthenticationHandler_ReauthenticateWithPassword_failure_logsUserWithoutCredentials(t *testing.T) {
	const (
		failed       = "reauthentication failed"
		unauthorized = "unauthorized reauthentication"
	)
	tests := []struct {
		name       string
		err        error
		wantLevel  string
		wantMsg    string
		wantReason any
	}{
		{caseWrongPassword, user.ErrPasswordMismatch, levelWarn, failed, "PASSWORD_MISMATCH"},
		{caseAccountLocked, authuc.ErrAccountLocked, levelWarn, failed, "ACCOUNT_LOCKED"},
		{caseUserDeleted, user.ErrUserNotFound, levelWarn, unauthorized, reasonUserNotFound},
		{caseSessionDeleted, session.ErrSessionNotFound, levelWarn, unauthorized, reasonSessionNotFound},
		{caseUnexpectedFailure, errInternal, levelError, "failed to reauthenticate with password", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, mp := newSSOLinkTestMeter(t)
			logger, logs := newBufferLogger()
			u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
			ctx := context.WithValue(t.Context(), ctxkey.User, u)
			ctx = context.WithValue(ctx, ctxkey.Session, sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)))

			handler.NewReauthenticationHandler(&stubReauthenticatePasswordExec{err: tt.err}, mp, logger).
				ReauthenticateWithPassword(httptest.NewRecorder(),
					httptest.NewRequestWithContext(ctx, http.MethodPost, reauthPath, strings.NewReader(reauthBody)))

			var got map[string]any
			if err := json.Unmarshal(logs.Bytes(), &got); err != nil {
				t.Fatalf("logs = %q, want one JSON record: %v", logs.String(), err)
			}
			want := map[string]any{
				"level": tt.wantLevel, "msg": tt.wantMsg, "user_id": u.ID().String(), "reason": tt.wantReason,
			}
			for k, v := range want {
				if got[k] != v {
					t.Errorf("%s = %v, want %v", k, got[k], v)
				}
			}
			for _, secret := range []string{testPassword, testAliceEmail} {
				if strings.Contains(logs.String(), secret) {
					t.Errorf("%q leaked into logs: %s", secret, logs.String())
				}
			}
		})
	}
}
