package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	emailChangePath      = "/auth/email-change"
	emailChangeToken     = "plain-change-token"
	emailChangeBody      = `{"token": "plain-change-token"}`
	emailChangeGoneBody  = `{"code":"GONE","message":"Email change link is invalid or has expired"}`
	emailChangeTakenBody = `{"code":"CONFLICT","message":"Email already registered","details":[` +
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

type emailChangeTest struct {
	exec   *stubConfirmEmailChangeExec
	reader *sdkmetric.ManualReader
	rec    *httptest.ResponseRecorder
}

func postConfirmEmailChange(t *testing.T, body string, err error) *emailChangeTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	et := &emailChangeTest{
		exec: &stubConfirmEmailChangeExec{err: err}, reader: reader, rec: httptest.NewRecorder(),
	}
	h := handler.NewEmailChangeHandler(et.exec, mp, testLogger)
	h.ConfirmEmailChange(et.rec,
		httptest.NewRequestWithContext(t.Context(), http.MethodPost, emailChangePath, strings.NewReader(body)))
	return et
}

func assertEmailChangeCounted(t *testing.T, reader *sdkmetric.ManualReader, result string) {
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
	et := postConfirmEmailChange(t, emailChangeBody, nil)

	if et.rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204: %s", et.rec.Code, et.rec.Body.String())
	}
	if et.rec.Body.Len() != 0 {
		t.Errorf("body = %q, want empty", et.rec.Body.String())
	}
	if et.exec.in.Token != emailChangeToken {
		t.Errorf("token = %q, want %q", et.exec.in.Token, emailChangeToken)
	}
	assertEmailChangeCounted(t, et.reader, "changed")
}

func TestEmailChangeHandler_ConfirmEmailChange_undecodableBody_returns400WithoutExecuting(t *testing.T) {
	et := postConfirmEmailChange(t, `{`, nil)

	if et.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", et.rec.Code)
	}
	if et.exec.calls != 0 {
		t.Errorf("Execute calls = %d, want 0", et.exec.calls)
	}
	assertEmailChangeCounted(t, et.reader, resultErrorValidation)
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
			et := postConfirmEmailChange(t, emailChangeBody, tt.err)

			if et.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", et.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(et.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			assertEmailChangeCounted(t, et.reader, tt.wantResult)
		})
	}
}
