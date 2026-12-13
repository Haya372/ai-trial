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
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
)

const (
	emailChangeRequestsPath = "/auth/me/email-change-requests"
	emailChangeNewEmail     = "new@example.com"
	emailChangeBody         = `{"newEmail": "new@example.com"}`
	emailChangeMetric       = "email_change_requests_total"
)

type stubRequestEmailChangeExec struct {
	calls int
	in    authuc.RequestEmailChangeInput
	out   authuc.RequestEmailChangeOutput
	err   error
}

func (s *stubRequestEmailChangeExec) Execute(
	_ context.Context, in authuc.RequestEmailChangeInput,
) (authuc.RequestEmailChangeOutput, error) {
	s.calls++
	s.in = in
	return s.out, s.err
}

type emailChangeTest struct {
	exec   *stubRequestEmailChangeExec
	reader *sdkmetric.ManualReader
	user   user.User
	sess   session.Session
	rec    *httptest.ResponseRecorder
	logs   string
}

// postRequestEmailChange serves the request with a context prepared the way
// RequireAuth does, with the user and the session in it.
func postRequestEmailChange(t *testing.T, body string, exec *stubRequestEmailChangeExec) *emailChangeTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	et := &emailChangeTest{
		exec:   exec,
		reader: reader,
		user:   u,
		sess:   session.New(uuid.New(), u.ID(), time.Now().Add(time.Hour)),
		rec:    httptest.NewRecorder(),
	}
	ctx := context.WithValue(t.Context(), ctxkey.User, et.user)
	ctx = context.WithValue(ctx, ctxkey.Session, et.sess)
	handler.NewEmailChangeHandler(exec, &stubConfirmEmailChangeExec{}, mp, logger).RequestEmailChange(et.rec,
		httptest.NewRequestWithContext(ctx, http.MethodPost, emailChangeRequestsPath, strings.NewReader(body)))
	et.logs = logs.String()
	return et
}

// assertEmailChangeCounted checks that the response was counted once with
// result, or not at all when result is empty.
func assertEmailChangeCounted(t *testing.T, reader *sdkmetric.ManualReader, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var got []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == emailChangeMetric {
				got = append(got, sum.DataPoints...)
			}
		}
	}
	if result == "" {
		if len(got) != 0 {
			t.Errorf("%s data points = %+v, want none", emailChangeMetric, got)
		}
		return
	}
	if len(got) != 1 {
		t.Fatalf("%s data points = %+v, want one", emailChangeMetric, got)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("result", result)),
		Value:      1,
	}, got[0], metricdatatest.IgnoreTimestamp())
}

// A taken address answers exactly like a free one, so the response does not
// reveal registration (SPEC-014); only the metric tells them apart.
func TestEmailChangeHandler_RequestEmailChange_accepted_returns202(t *testing.T) {
	tests := []struct {
		outcome    authuc.EmailChangeRequestOutcome
		wantResult string
	}{
		{authuc.EmailChangeRequestSent, "sent"},
		{authuc.EmailChangeRequestSilentTaken, "silent_taken"},
	}
	for _, tt := range tests {
		t.Run(string(tt.outcome), func(t *testing.T) {
			et := postRequestEmailChange(t, emailChangeBody,
				&stubRequestEmailChangeExec{out: authuc.RequestEmailChangeOutput{Outcome: tt.outcome}})

			if et.rec.Code != http.StatusAccepted {
				t.Errorf("status = %d, want 202: %s", et.rec.Code, et.rec.Body.String())
			}
			if et.rec.Body.Len() != 0 {
				t.Errorf("body = %q, want empty", et.rec.Body.String())
			}
			want := authuc.RequestEmailChangeInput{User: et.user, Session: et.sess, NewEmail: emailChangeNewEmail}
			if et.exec.in != want {
				t.Errorf("input = %+v, want %+v", et.exec.in, want)
			}
			assertEmailChangeCounted(t, et.reader, tt.wantResult)
		})
	}
}

func TestEmailChangeHandler_RequestEmailChange_errors(t *testing.T) {
	validation := func(code, msg string) error {
		return &domain.ValidationError{Details: []domain.ValidationDetail{{Field: "newEmail", Code: code, Message: msg}}}
	}
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{"invalid format", validation(user.CodeInvalidEmailFormat, "Invalid email format"), http.StatusBadRequest,
			`{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
				`{"field":"newEmail","code":"INVALID_FORMAT","message":"Invalid email format"}]}`,
			resultErrorValidation},
		{"same as current", validation(authuc.CodeSameAsCurrentEmail, "New email is the same as the current one"),
			http.StatusBadRequest,
			`{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
				`{"field":"newEmail","code":"SAME_AS_CURRENT","message":"New email is the same as the current one"}]}`,
			"same_as_current"},
		{caseReauthExpired, fmt.Errorf("check: %w", authuc.ErrReauthRequired), http.StatusForbidden,
			reauthRequiredBody, resultReauthRequired},
		{"limit reached", fmt.Errorf("request: %w", &ratelimit.LimitExceededError{RetryAfter: 90*time.Second + 1}),
			http.StatusTooManyRequests, `{"code":"TOO_MANY_REQUESTS","message":"Too many requests"}`, "rate_limited"},
		{caseUserDeleted, fmt.Errorf("lock: %w", user.ErrUserNotFound), http.StatusUnauthorized,
			accountUnauthorizedBody, ""},
		{caseSessionDeleted, session.ErrSessionNotFound, http.StatusUnauthorized, accountUnauthorizedBody, ""},
		{caseUnmappedDomainError, user.ErrPasswordNotSet, http.StatusInternalServerError,
			accountInternalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			et := postRequestEmailChange(t, emailChangeBody, &stubRequestEmailChangeExec{err: tt.err})

			if et.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", et.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(et.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertEmailChangeCounted(t, et.reader, tt.wantResult)
			if strings.Contains(et.logs, emailChangeNewEmail) {
				t.Errorf("the new address leaked into logs: %s", et.logs)
			}
		})
	}
}

func TestEmailChangeHandler_RequestEmailChange_limitReached_setsRetryAfterRoundedUp(t *testing.T) {
	et := postRequestEmailChange(t, emailChangeBody, &stubRequestEmailChangeExec{
		err: &ratelimit.LimitExceededError{RetryAfter: 90*time.Second + time.Millisecond},
	})

	if got := et.rec.Header().Get("Retry-After"); got != "91" {
		t.Errorf("Retry-After = %q, want 91", got)
	}
}

// An address net/mail cannot parse fails the JSON decoding, so it is answered
// without details like a malformed body (SPEC-014). A missing or null address
// skips that parsing and must be answered the same way.
func TestEmailChangeHandler_RequestEmailChange_undecodableBody_returns400WithoutExecute(t *testing.T) {
	for name, body := range map[string]string{
		"not json":        "not json",
		"unparsable":      `{"newEmail": "not an address"}`,
		"empty address":   `{"newEmail": ""}`,
		"missing address": `{}`,
		"null address":    `{"newEmail": null}`,
	} {
		t.Run(name, func(t *testing.T) {
			et := postRequestEmailChange(t, body, &stubRequestEmailChangeExec{})

			if et.rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", et.rec.Code)
			}
			var got map[string]any
			if err := json.Unmarshal(et.rec.Body.Bytes(), &got); err != nil || got["code"] != codeValidationError ||
				got["details"] != nil {
				t.Errorf("body = %s, want VALIDATION_ERROR without details", et.rec.Body.String())
			}
			if et.exec.calls != 0 {
				t.Errorf("Execute() called %d times, want 0", et.exec.calls)
			}
			assertEmailChangeCounted(t, et.reader, resultErrorValidation)
		})
	}
}

func TestEmailChangeHandler_RequestEmailChange_notAuthenticated_returns401WithoutExecute(t *testing.T) {
	reader, mp := newSSOLinkTestMeter(t)
	exec := &stubRequestEmailChangeExec{}
	rec := httptest.NewRecorder()
	handler.NewEmailChangeHandler(exec, &stubConfirmEmailChangeExec{}, mp, testLogger).RequestEmailChange(rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, emailChangeRequestsPath,
			strings.NewReader(emailChangeBody)))

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", exec.calls)
	}
	assertEmailChangeCounted(t, reader, "")
}

func TestEmailChangeHandler_RequestEmailChange_internalError_logsUserWithoutAddress(t *testing.T) {
	et := postRequestEmailChange(t, emailChangeBody, &stubRequestEmailChangeExec{err: errInternal})

	var got map[string]any
	if err := json.Unmarshal([]byte(et.logs), &got); err != nil {
		t.Fatalf("logs = %q, want one JSON record: %v", et.logs, err)
	}
	if got["level"] != levelError || got["user_id"] != et.user.ID().String() {
		t.Errorf("log = %v, want an ERROR with the user ID", got)
	}
}

const (
	emailChangePath        = "/auth/email-change"
	emailChangeToken       = "plain-change-token"
	confirmEmailChangeBody = `{"token": "plain-change-token"}`
	emailChangeGoneBody    = `{"code":"GONE","message":"Email change link is invalid or has expired"}`
	emailChangeTakenBody   = `{"code":"CONFLICT","message":"Email already registered","details":[` +
		`{"field":"","code":"EMAIL_TAKEN","message":"Email already registered"}]}`
	emailChangeInternalBody = `{"code":"INTERNAL_ERROR","message":"Internal server error"}`
)

type stubConfirmEmailChangeExec struct {
	calls int
	in    authuc.ConfirmEmailChangeInput
	err   error
}

func (s *stubConfirmEmailChangeExec) Execute(_ context.Context, in authuc.ConfirmEmailChangeInput) error {
	s.calls++
	s.in = in
	return s.err
}

type confirmEmailChangeTest struct {
	exec   *stubConfirmEmailChangeExec
	reader *sdkmetric.ManualReader
	rec    *httptest.ResponseRecorder
}

func postConfirmEmailChange(t *testing.T, body string, err error) *confirmEmailChangeTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	et := &confirmEmailChangeTest{
		exec: &stubConfirmEmailChangeExec{err: err}, reader: reader, rec: httptest.NewRecorder(),
	}
	h := handler.NewEmailChangeHandler(&stubRequestEmailChangeExec{}, et.exec, mp, testLogger)
	h.ConfirmEmailChange(et.rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, emailChangePath, strings.NewReader(body)))
	return et
}

func assertEmailChangeConfirmationCounted(t *testing.T, reader *sdkmetric.ManualReader, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var points []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "email_change_confirmations_total" {
				points = append(points, sum.DataPoints...)
			}
		}
	}
	if len(points) != 1 {
		t.Fatalf("email_change_confirmations_total data points = %+v, want one", points)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("result", result)),
		Value:      1,
	}, points[0], metricdatatest.IgnoreTimestamp())
}

func TestEmailChangeHandler_ConfirmEmailChange_success_returns204(t *testing.T) {
	et := postConfirmEmailChange(t, confirmEmailChangeBody, nil)

	if et.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", et.rec.Code, et.rec.Body.String())
	}
	if et.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", et.rec.Body.String())
	}
	if et.exec.in.Token != emailChangeToken {
		t.Errorf("token = %q, want %q", et.exec.in.Token, emailChangeToken)
	}
	assertEmailChangeConfirmationCounted(t, et.reader, "changed")
}

func TestEmailChangeHandler_ConfirmEmailChange_undecodableBody_returns400WithoutExecuting(t *testing.T) {
	et := postConfirmEmailChange(t, `{`, nil)

	if et.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", et.rec.Code)
	}
	if et.exec.calls != 0 {
		t.Errorf("Execute calls = %d, want 0", et.exec.calls)
	}
	assertEmailChangeConfirmationCounted(t, et.reader, resultErrorValidation)
}

func TestEmailChangeHandler_ConfirmEmailChange_errors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
		wantResult string
	}{
		{"empty token", &domain.ValidationError{}, http.StatusBadRequest,
			validationFailedBody, resultErrorValidation},
		{"unknown link", fmt.Errorf("find: %w", emailchangerequest.ErrEmailChangeRequestNotFound),
			http.StatusGone, emailChangeGoneBody, "invalid_or_expired"},
		{"expired link", fmt.Errorf("check: %w", emailchangerequest.ErrEmailChangeRequestExpired),
			http.StatusGone, emailChangeGoneBody, "invalid_or_expired"},
		{"taken", fmt.Errorf("check: %w", user.ErrEmailTaken),
			http.StatusConflict, emailChangeTakenBody, "email_taken"},
		{caseUnmappedDomainError, user.ErrUserNotFound, http.StatusInternalServerError,
			emailChangeInternalBody, resultErrorInternal},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError,
			emailChangeInternalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			et := postConfirmEmailChange(t, confirmEmailChangeBody, tt.err)

			if et.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", et.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(et.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertEmailChangeConfirmationCounted(t, et.reader, tt.wantResult)
		})
	}
}
