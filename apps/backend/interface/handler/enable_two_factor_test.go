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

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	caseEnableInvalidFormat  = "invalid format"
	caseEnableAlreadyEnabled = "already enabled"
	resultEnableExpired      = "expired"
)

type stubEnableExec struct {
	calls int
	in    twofactor.EnableInput
	out   twofactor.EnableOutput
	err   error
}

func (s *stubEnableExec) Execute(_ context.Context, in twofactor.EnableInput) (twofactor.EnableOutput, error) {
	s.calls++
	s.in = in
	return s.out, s.err
}

type enableResult struct {
	exec *stubEnableExec
	rec  *httptest.ResponseRecorder
	logs fmt.Stringer
	user user.User
	sess session.Session
}

// postEnableTwoFactor calls the handler with the user and session in the
// context, as RequireAuth puts them, unless signedOut.
func postEnableTwoFactor(
	t *testing.T, body string, err error, signedOut bool,
) (*enableResult, func(string)) {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	plains := makePlainCodes(t)
	res := &enableResult{
		exec: &stubEnableExec{err: err, out: twofactor.EnableOutput{RecoveryCodes: plains}},
		rec:  httptest.NewRecorder(),
		logs: logs,
		user: u,
		sess: sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour)),
	}
	ctx := t.Context()
	if !signedOut {
		ctx = context.WithValue(ctx, ctxkey.User, res.user)
		ctx = context.WithValue(ctx, ctxkey.Session, res.sess)
	}
	h := handler.NewTwoFactorHandler(nil, res.exec, nil, nil, mp, logger)
	h.EnableTwoFactor(res.rec, httptest.NewRequestWithContext(
		ctx, http.MethodPost, twoFactorPath, strings.NewReader(body)))
	return res, func(result string) { assertCountedOnce(t, reader, metricEnablements, result) }
}

func TestTwoFactorHandler_EnableTwoFactor_returnsRecoveryCodes(t *testing.T) {
	res, assertCounted := postEnableTwoFactor(t, `{"code":"123456"}`, nil, false)

	if res.rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", res.rec.Code, res.rec.Body)
	}
	var body struct {
		RecoveryCodes []string `json:"recoveryCodes"`
	}
	if err := json.Unmarshal(res.rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body.RecoveryCodes) != len(res.exec.out.RecoveryCodes) {
		t.Fatalf("len(recoveryCodes) = %d, want %d", len(body.RecoveryCodes), len(res.exec.out.RecoveryCodes))
	}
	for i, p := range res.exec.out.RecoveryCodes {
		if body.RecoveryCodes[i] != p.Display() {
			t.Errorf("recoveryCodes[%d] = %q, want %q", i, body.RecoveryCodes[i], p.Display())
		}
	}
	in := res.exec.in
	if in.User.ID() != res.user.ID() || in.Session.ID() != res.sess.ID() || in.Code != "123456" {
		t.Errorf("use case input = %s/%s/%q, want the context's user and session and the code",
			in.User.ID(), in.Session.ID(), in.Code)
	}
	assertCounted("enabled")
}

func TestTwoFactorHandler_EnableTwoFactor_mapsErrors(t *testing.T) {
	const (
		invalidFormatBody = `{"code":"VALIDATION_ERROR","message":"Validation failed",` +
			`"details":[{"field":"code","code":"INVALID_FORMAT","message":"code must be 6 digits"}]}`
		codeMismatchBody = `{"code":"VALIDATION_ERROR","message":"Validation failed",` +
			`"details":[{"field":"code","code":"CODE_MISMATCH","message":"Code is incorrect"}]}`
		alreadyEnabledBody = `{"code":"CONFLICT","message":"Two-factor authentication is already enabled",` +
			`"details":[{"field":"","code":"TWO_FACTOR_ALREADY_ENABLED",` +
			`"message":"Two-factor authentication is already enabled"}]}`
		goneBody = `{"code":"GONE","message":"The registration has expired"}`
	)
	invalidFormat := &domain.ValidationError{Details: []domain.ValidationDetail{{
		Field: fieldCode, Code: codeInvalidFormat, Message: "code must be 6 digits",
	}}}
	cases := []struct {
		name   string
		err    error
		status int
		body   string
		result string
	}{
		{caseEnableInvalidFormat, invalidFormat, http.StatusBadRequest, invalidFormatBody, "error_validation"},
		{"code mismatch", fmt.Errorf("wrap: %w", twofactorcredential.ErrTotpCodeMismatch),
			http.StatusBadRequest, codeMismatchBody, "code_mismatch"},
		{caseEnableAlreadyEnabled, fmt.Errorf("wrap: %w", twofactorcredential.ErrTwoFactorAlreadyEnabled),
			http.StatusConflict, alreadyEnabledBody, "conflict_already_enabled"},
		{"no registration", fmt.Errorf("wrap: %w", totpregistration.ErrTotpRegistrationNotFound),
			http.StatusGone, goneBody, resultEnableExpired},
		{"expired registration", fmt.Errorf("wrap: %w", totpregistration.ErrTotpRegistrationExpired),
			http.StatusGone, goneBody, resultEnableExpired},
		{"another session", fmt.Errorf("wrap: %w", totpregistration.ErrTotpRegistrationSessionMismatch),
			http.StatusGone, goneBody, resultEnableExpired},
		{caseUserDeleted, fmt.Errorf("wrap: %w", user.ErrUserNotFound),
			http.StatusUnauthorized, accountUnauthorizedBody, resultUnauthorized},
		{caseUnexpectedFailure, errUnexpected,
			http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, assertCounted := postEnableTwoFactor(t, `{"code":"123456"}`, tc.err, false)

			if res.rec.Code != tc.status {
				t.Errorf("status = %d, want %d", res.rec.Code, tc.status)
			}
			assertJSONBody(t, res.rec, tc.body)
			assertCounted(tc.result)
		})
	}
}

func TestTwoFactorHandler_EnableTwoFactor_rejectsUndecodableBody(t *testing.T) {
	res, assertCounted := postEnableTwoFactor(t, `{"code":`, nil, false)

	if res.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", res.rec.Code)
	}
	if res.exec.calls != 0 {
		t.Errorf("use case calls = %d, want 0", res.exec.calls)
	}
	assertCounted("error_validation")
}

func TestTwoFactorHandler_EnableTwoFactor_withoutSessionInContext_returns401(t *testing.T) {
	res, assertCounted := postEnableTwoFactor(t, `{"code":"123456"}`, nil, true)

	if res.rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", res.rec.Code)
	}
	assertJSONBody(t, res.rec, accountUnauthorizedBody)
	if res.exec.calls != 0 {
		t.Errorf("use case calls = %d, want 0", res.exec.calls)
	}
	assertCounted(resultUnauthorized)
}

func TestTwoFactorHandler_EnableTwoFactor_doesNotLogCodes(t *testing.T) {
	const code = "987654"
	for _, err := range []error{nil, errUnexpected, twofactorcredential.ErrTotpCodeMismatch} {
		res, _ := postEnableTwoFactor(t, `{"code":"`+code+`"}`, err, false)

		logs := res.logs.String()
		secrets := make([]string, 0, 1+len(res.exec.out.RecoveryCodes))
		secrets = append(secrets, code)
		for _, p := range res.exec.out.RecoveryCodes {
			secrets = append(secrets, p.Display())
		}
		for _, s := range secrets {
			if strings.Contains(logs, s) {
				t.Errorf("logs for err=%v contain %q:\n%s", err, s, logs)
			}
		}
	}
}
