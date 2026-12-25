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

const (
	changePasswordPath = "/auth/me/password"
	setupPasswordPath  = "/auth/me/password-setup"

	testNewPassword    = "NewSecure2@"
	changePasswordBody = `{"currentPassword": "SecurePass1!", "newPassword": "NewSecure2@"}`
	setupPasswordBody  = `{"newPassword": "NewSecure2@"}`

	accountUnauthorizedBody = `{"code":"UNAUTHORIZED","message":"Authentication required"}`
	accountInternalBody     = `{"code":"INTERNAL_ERROR","message":"Internal server error"}`
	newPasswordTooShortBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
		`{"field":"newPassword","code":"TOO_SHORT","message":"Password must be at least 8 characters"}]}`
)

type stubChangePasswordExec struct {
	calls int
	in    authuc.ChangePasswordInput
	err   error
}

func (s *stubChangePasswordExec) Execute(_ context.Context, in authuc.ChangePasswordInput) error {
	s.calls++
	s.in = in
	return s.err
}

type stubSetupPasswordExec struct {
	calls int
	in    authuc.SetupPasswordInput
	err   error
}

func (s *stubSetupPasswordExec) Execute(_ context.Context, in authuc.SetupPasswordInput) error {
	s.calls++
	s.in = in
	return s.err
}

type passwordTest struct {
	change *stubChangePasswordExec
	setup  *stubSetupPasswordExec
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
}

// newPasswordTest prepares a request context the way RequireAuth does, with
// the user and the session in it.
func newPasswordTest(t *testing.T, err error) (*passwordTest, *handler.PasswordHandler, context.Context) {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	pt := &passwordTest{
		change: &stubChangePasswordExec{err: err},
		setup:  &stubSetupPasswordExec{err: err},
		reader: reader,
		user:   u,
		sess:   sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:    httptest.NewRecorder(),
	}
	ctx := context.WithValue(t.Context(), ctxkey.User, pt.user)
	ctx = context.WithValue(ctx, ctxkey.Session, pt.sess)
	return pt, handler.NewPasswordHandler(pt.change, pt.setup, mp, testLogger), ctx
}

func postChangePassword(t *testing.T, body string, err error) *passwordTest {
	t.Helper()
	pt, h, ctx := newPasswordTest(t, err)
	h.ChangePassword(pt.rec,
		httptest.NewRequestWithContext(ctx, http.MethodPost, changePasswordPath, strings.NewReader(body)))
	return pt
}

func postSetupPassword(t *testing.T, body string, err error) *passwordTest {
	t.Helper()
	pt, h, ctx := newPasswordTest(t, err)
	h.SetupPassword(pt.rec,
		httptest.NewRequestWithContext(ctx, http.MethodPost, setupPasswordPath, strings.NewReader(body)))
	return pt
}

// assertPasswordCounted checks that metric counted the response once with
// result, or not at all when result is empty, and that no other password
// metric counted it.
func assertPasswordCounted(t *testing.T, reader *sdkmetric.ManualReader, metric, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	got := map[string][]metricdata.DataPoint[int64]{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				got[m.Name] = append(got[m.Name], sum.DataPoints...)
			}
		}
	}
	for _, name := range []string{"password_changes_total", "password_setups_total"} {
		if name == metric && result != "" {
			continue
		}
		if len(got[name]) != 0 {
			t.Errorf("%s data points = %+v, want none", name, got[name])
		}
	}
	if result == "" {
		return
	}
	if len(got[metric]) != 1 {
		t.Fatalf("%s data points = %+v, want one", metric, got[metric])
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("result", result)),
		Value:      1,
	}, got[metric][0], metricdatatest.IgnoreTimestamp())
}

func TestPasswordHandler_ChangePassword_success_returns204(t *testing.T) {
	pt := postChangePassword(t, changePasswordBody, nil)

	if pt.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", pt.rec.Code, pt.rec.Body.String())
	}
	if pt.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", pt.rec.Body.String())
	}
	want := authuc.ChangePasswordInput{
		User: pt.user, Session: pt.sess, CurrentPassword: testPassword, NewPassword: testNewPassword,
	}
	if pt.change.in != want {
		t.Errorf("input = %+v, want %+v", pt.change.in, want)
	}
	assertPasswordCounted(t, pt.reader, "password_changes_total", "changed")
}

func TestPasswordHandler_ChangePassword_errors(t *testing.T) {
	const mismatchBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
		`{"field":"currentPassword","code":"PASSWORD_MISMATCH","message":"Password is incorrect"}]}`
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{"empty current password", &domain.ValidationError{}, http.StatusBadRequest,
			validationFailedBody, resultErrorValidation},
		{"invalid new password", &domain.ValidationError{Details: []domain.ValidationDetail{{
			Field: fieldNewPassword, Code: user.CodePasswordTooShort, Message: "Password must be at least 8 characters",
		}}}, http.StatusBadRequest, newPasswordTooShortBody, resultErrorValidation},
		{caseWrongPassword, fmt.Errorf("compare: %w", user.ErrPasswordMismatch), http.StatusBadRequest,
			mismatchBody, "password_mismatch"},
		{caseAccountLocked, authuc.ErrAccountLocked, http.StatusBadRequest, mismatchBody, "locked"},
		{caseNoPassword, fmt.Errorf("change: %w", user.ErrPasswordNotSet), http.StatusConflict,
			`{"code":"CONFLICT","message":"Account has no password","details":[` +
				`{"field":"","code":"PASSWORD_NOT_SET","message":"Account has no password"}]}`, "password_not_set"},
		{caseUserDeleted, user.ErrUserNotFound, http.StatusUnauthorized, accountUnauthorizedBody, ""},
		{caseSessionDeleted, session.ErrSessionNotFound, http.StatusUnauthorized, accountUnauthorizedBody, ""},
		{caseUnmappedDomainError, user.ErrPasswordAlreadySet, http.StatusInternalServerError,
			accountInternalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pt := postChangePassword(t, changePasswordBody, tt.err)

			if pt.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", pt.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(pt.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertPasswordCounted(t, pt.reader, "password_changes_total", tt.wantResult)
		})
	}
}

func TestPasswordHandler_SetupPassword_success_returns204(t *testing.T) {
	pt := postSetupPassword(t, setupPasswordBody, nil)

	if pt.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", pt.rec.Code, pt.rec.Body.String())
	}
	if pt.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", pt.rec.Body.String())
	}
	want := authuc.SetupPasswordInput{User: pt.user, Session: pt.sess, NewPassword: testNewPassword}
	if pt.setup.in != want {
		t.Errorf("input = %+v, want %+v", pt.setup.in, want)
	}
	assertPasswordCounted(t, pt.reader, "password_setups_total", "set")
}

func TestPasswordHandler_SetupPassword_errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{"invalid new password", &domain.ValidationError{Details: []domain.ValidationDetail{{
			Field: fieldNewPassword, Code: user.CodePasswordTooShort, Message: "Password must be at least 8 characters",
		}}}, http.StatusBadRequest, newPasswordTooShortBody, resultErrorValidation},
		{caseReauthExpired, fmt.Errorf("check: %w", authuc.ErrReauthRequired), http.StatusForbidden,
			reauthRequiredBody, resultReauthRequired},
		{"password already set", fmt.Errorf("set: %w", user.ErrPasswordAlreadySet), http.StatusConflict,
			`{"code":"CONFLICT","message":"Account already has a password","details":[` +
				`{"field":"","code":"PASSWORD_ALREADY_SET","message":"Account already has a password"}]}`,
			"already_set"},
		{caseUserDeleted, user.ErrUserNotFound, http.StatusUnauthorized, accountUnauthorizedBody, ""},
		{caseSessionDeleted, session.ErrSessionNotFound, http.StatusUnauthorized, accountUnauthorizedBody, ""},
		{caseUnmappedDomainError, user.ErrPasswordNotSet, http.StatusInternalServerError,
			accountInternalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pt := postSetupPassword(t, setupPasswordBody, tt.err)

			if pt.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", pt.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(pt.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertPasswordCounted(t, pt.reader, "password_setups_total", tt.wantResult)
		})
	}
}

func TestPasswordHandler_invalidJSON_returns400WithoutExecute(t *testing.T) {
	tests := []struct {
		name       string
		changeBody string
		setupBody  string
	}{
		{caseNotJSON, notJSONBody, notJSONBody},
		{caseTrailingData, changePasswordBody + "xyz", setupPasswordBody + "xyz"},
	}
	for _, tt := range tests {
		t.Run(tt.name+"/change", func(t *testing.T) {
			pt := postChangePassword(t, tt.changeBody, nil)

			if pt.rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", pt.rec.Code)
			}
			if pt.change.calls != 0 {
				t.Errorf("Execute() called %d times, want 0", pt.change.calls)
			}
			assertPasswordCounted(t, pt.reader, "password_changes_total", resultErrorValidation)
		})
		t.Run(tt.name+"/setup", func(t *testing.T) {
			pt := postSetupPassword(t, tt.setupBody, nil)

			if pt.rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", pt.rec.Code)
			}
			if pt.setup.calls != 0 {
				t.Errorf("Execute() called %d times, want 0", pt.setup.calls)
			}
			assertPasswordCounted(t, pt.reader, "password_setups_total", resultErrorValidation)
		})
	}
}

func TestPasswordHandler_notAuthenticated_returns401WithoutExecute(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		body  string
		serve func(h *handler.PasswordHandler) http.HandlerFunc
	}{
		{"change", changePasswordPath, changePasswordBody,
			func(h *handler.PasswordHandler) http.HandlerFunc { return h.ChangePassword }},
		{"setup", setupPasswordPath, setupPasswordBody,
			func(h *handler.PasswordHandler) http.HandlerFunc { return h.SetupPassword }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader, mp := newSSOLinkTestMeter(t)
			change, setup := &stubChangePasswordExec{}, &stubSetupPasswordExec{}
			rec := httptest.NewRecorder()
			tt.serve(handler.NewPasswordHandler(change, setup, mp, testLogger))(
				rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, tt.path, strings.NewReader(tt.body)))

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", rec.Code)
			}
			if change.calls != 0 || setup.calls != 0 {
				t.Errorf("Execute() called change %d, setup %d times, want 0", change.calls, setup.calls)
			}
			assertPasswordCounted(t, reader, "", "")
		})
	}
}

func TestPasswordHandler_ChangePassword_failure_logsUserWithoutCredentials(t *testing.T) {
	const (
		failed       = "password change failed"
		unauthorized = "unauthorized password change"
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
		{caseUnexpectedFailure, errInternal, levelError, "failed to change password", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := servePasswordWithLogger(t, tt.err, func(h *handler.PasswordHandler) http.HandlerFunc {
				return h.ChangePassword
			}, changePasswordPath, changePasswordBody)
			assertPasswordLog(t, logs, tt.wantLevel, tt.wantMsg, tt.wantReason)
		})
	}
}

func TestPasswordHandler_SetupPassword_failure_logsUserWithoutCredentials(t *testing.T) {
	const unauthorized = "unauthorized password setup"
	tests := []struct {
		name       string
		err        error
		wantLevel  string
		wantMsg    string
		wantReason any
	}{
		{caseUserDeleted, user.ErrUserNotFound, levelWarn, unauthorized, reasonUserNotFound},
		{caseSessionDeleted, session.ErrSessionNotFound, levelWarn, unauthorized, reasonSessionNotFound},
		{caseUnexpectedFailure, errInternal, levelError, "failed to set up password", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := servePasswordWithLogger(t, tt.err, func(h *handler.PasswordHandler) http.HandlerFunc {
				return h.SetupPassword
			}, setupPasswordPath, setupPasswordBody)
			assertPasswordLog(t, logs, tt.wantLevel, tt.wantMsg, tt.wantReason)
		})
	}
}

type passwordLogs struct {
	raw    string
	record map[string]any
	userID string
}

func servePasswordWithLogger(
	t *testing.T, err error, serve func(h *handler.PasswordHandler) http.HandlerFunc, path, body string,
) passwordLogs {
	t.Helper()
	_, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	ctx := context.WithValue(t.Context(), ctxkey.User, u)
	ctx = context.WithValue(ctx, ctxkey.Session, sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)))
	h := handler.NewPasswordHandler(&stubChangePasswordExec{err: err}, &stubSetupPasswordExec{err: err}, mp, logger)

	serve(h)(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodPost, path, strings.NewReader(body)))

	var got map[string]any
	if err := json.Unmarshal(logs.Bytes(), &got); err != nil {
		t.Fatalf("logs = %q, want one JSON record: %v", logs.String(), err)
	}
	return passwordLogs{raw: logs.String(), record: got, userID: u.ID().String()}
}

func assertPasswordLog(t *testing.T, logs passwordLogs, level, msg string, reason any) {
	t.Helper()
	want := map[string]any{"level": level, "msg": msg, "user_id": logs.userID, "reason": reason}
	for k, v := range want {
		if logs.record[k] != v {
			t.Errorf("%s = %v, want %v", k, logs.record[k], v)
		}
	}
	for _, secret := range []string{testPassword, testNewPassword, testAliceEmail} {
		if strings.Contains(logs.raw, secret) {
			t.Errorf("%q leaked into logs: %s", secret, logs.raw)
		}
	}
}
