package handler_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/metric/metricdata/metricdatatest"
)

const (
	testSessionCookieName = "session_id"
	testPassword          = "SecurePass1!"
	fieldEmail            = "email"
	fieldPassword         = "password"
	codeValidationError   = "VALIDATION_ERROR"
	codeInternalError     = "INTERNAL_ERROR"
	codeUnauthorized      = "UNAUTHORIZED"
	testSSOProvider       = "mock"
	codeGone              = "GONE"
	codeNotFound          = "NOT_FOUND"
	// codeSSOEmailAnotherMethod is the detail code of the SSO 409 responses.
	codeSSOEmailAnotherMethod = "SSO_EMAIL_ANOTHER_METHOD"
	codeInvalidDateRange      = "INVALID_DATE_RANGE"
	fieldScope                = "scope"
	codeRequired              = "REQUIRED"

	// Names of the undecodable-body cases shared across handler tests.
	caseNotJSON      = "not json"
	caseMalformed    = "malformed"
	caseTrailingData = "trailing data"

	// notJSONBody is a request body that is not JSON at all.
	notJSONBody = "not json"

	// Recurrence JSON field keys and common values used across handler tests.
	keyRecurrence        = "recurrence"
	keyPattern           = "pattern"
	keyType              = "type"
	keyEnd               = "end"
	keyTimezone          = "timezone"
	valWeekly            = "weekly"
	valCount             = "count"
	valUntilDate         = "until_date"
	valMonthlyNthWeekday = "monthly_nth_weekday"
	valUTC               = "UTC"
	valAsiaTokyoTZ       = "Asia/Tokyo"
	jsonNull             = "null"

	// SSO status and field constants used across SSO handler tests.
	testAliceEmail     = "alice@example.com"
	statusRegistered   = "registered"
	statusLinkRequired = "link_required"
	fieldCode          = "code"
	fieldState         = "state"
)

var (
	errUnexpected = errors.New("unexpected error")
	errInternal   = errors.New("internal error")
	testLogger    = slog.New(slog.DiscardHandler)
)

// secretShareToken is a share token value that must never appear in logs.
const secretShareToken = "s3cr3t-share-token-value"

// newBufferLogger returns a logger that writes JSON records into the returned
// buffer, so tests can assert on everything a handler logged.
func newBufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})), &buf
}

func assertShareTokenNotLogged(t *testing.T, logs *bytes.Buffer) {
	t.Helper()
	if logs.Len() == 0 {
		t.Fatal("expected the handler to log something")
	}
	if strings.Contains(logs.String(), secretShareToken) {
		t.Fatalf("share token leaked into logs:\n%s", logs.String())
	}
}

// Case names, metric results and log values shared by the account handler
// tests, which goconst requires as constants.
const (
	caseWrongPassword       = "wrong password"
	caseAccountLocked       = "account locked"
	caseUserDeleted         = "user deleted"
	caseSessionDeleted      = "session deleted"
	caseUnmappedDomainError = "unmapped domain error"
	caseUnexpectedFailure   = "unexpected failure"
	resultErrorValidation   = "error_validation"
	resultErrorInternal     = "error_internal"
	reasonUserNotFound      = "USER_NOT_FOUND"
	reasonSessionNotFound   = "SESSION_NOT_FOUND"
	// validationFailedBody is a 400 whose ValidationError has no details.
	validationFailedBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[]}`
	levelWarn            = "WARN"
	levelError           = "ERROR"
	fieldNewPassword     = "newPassword"
	caseReauthExpired    = "reauthentication expired"
	reauthRequiredBody   = `{"code":"REAUTH_REQUIRED","message":"Reauthentication required"}`
	resultReauthRequired = "reauth_required"
	caseNoPassword       = "no password"
)

// assertCountedWith checks that the counter named metric was counted once
// with exactly attrs, or not at all when attrs is empty.
func assertCountedWith(t *testing.T, reader *sdkmetric.ManualReader, metric string, attrs ...attribute.KeyValue) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var got []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == metric {
				got = append(got, sum.DataPoints...)
			}
		}
	}
	if len(attrs) == 0 {
		if len(got) != 0 {
			t.Errorf("%s data points = %+v, want none", metric, got)
		}
		return
	}
	if len(got) != 1 {
		t.Fatalf("%s data points = %+v, want one", metric, got)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attrs...),
		Value:      1,
	}, got[0], metricdatatest.IgnoreTimestamp())
}

// assertCountedOnce checks that the counter named metric was counted once
// with result, or not at all when result is empty.
func assertCountedOnce(t *testing.T, reader *sdkmetric.ManualReader, metric, result string) {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	var got []metricdata.DataPoint[int64]
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == metric {
				got = append(got, sum.DataPoints...)
			}
		}
	}
	if result == "" {
		if len(got) != 0 {
			t.Errorf("%s data points = %+v, want none", metric, got)
		}
		return
	}
	if len(got) != 1 {
		t.Fatalf("%s data points = %+v, want one", metric, got)
	}
	metricdatatest.AssertEqual(t, metricdata.DataPoint[int64]{
		Attributes: attribute.NewSet(attribute.String("result", result)),
		Value:      1,
	}, got[0], metricdatatest.IgnoreTimestamp())
}

func assertExpiredSessionCookie(t *testing.T, cookies []*http.Cookie) {
	t.Helper()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v, want one", cookies)
	}
	c := cookies[0]
	if c.Name != testSessionCookieName || c.Value != "" || c.MaxAge >= 0 || c.Path != "/" ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v, want an expired HttpOnly Secure SameSite=Strict session_id on /", c)
	}
}
