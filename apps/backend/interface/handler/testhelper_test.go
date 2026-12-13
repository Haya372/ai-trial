package handler_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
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
	// codeSSOEmailAnotherMethod is the detail code of the SSO 409 responses.
	codeSSOEmailAnotherMethod = "SSO_EMAIL_ANOTHER_METHOD"
	codeInvalidDateRange      = "INVALID_DATE_RANGE"
	fieldScope                = "scope"
	codeRequired              = "REQUIRED"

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
	validationFailedBody = `{"code":"VALIDATION_ERROR","message":"Validation failed"}`
	levelWarn            = "WARN"
	levelError           = "ERROR"
	fieldNewPassword     = "newPassword"
	caseReauthExpired    = "reauthentication expired"
	reauthRequiredBody   = `{"code":"REAUTH_REQUIRED","message":"Reauthentication required"}`
	resultReauthRequired = "reauth_required"
	caseNoPassword       = "no password"
)
