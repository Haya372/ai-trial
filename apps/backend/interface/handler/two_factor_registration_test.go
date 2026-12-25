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

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/totpregistration"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
	"github.com/Haya372/ai-trial/backend/usecase/twofactor"
)

const (
	startRegistrationPath = "/auth/me/two-factor-authentication/registrations"
	metricEnablements     = "two_factor_enablements_total"
	resultUnauthorized    = "unauthorized"
)

type stubStartRegistrationExec struct {
	calls int
	in    twofactor.StartRegistrationInput
	out   twofactor.StartRegistrationOutput
	err   error
}

func (s *stubStartRegistrationExec) Execute(
	_ context.Context, in twofactor.StartRegistrationInput,
) (twofactor.StartRegistrationOutput, error) {
	s.calls++
	s.in = in
	return s.out, s.err
}

func mustTestSecret(t *testing.T) totp.Secret {
	t.Helper()
	s, err := totp.NewSecret([]byte("12345678901234567890"))
	if err != nil {
		t.Fatalf("NewSecret: %v", err)
	}
	return s
}

type startRegistrationResult struct {
	exec *stubStartRegistrationExec
	rec  *httptest.ResponseRecorder
	logs fmt.Stringer
	user user.User
	sess session.Session
}

// postStartRegistration calls the handler with the user and session in the
// context, as RequireAuth puts them, unless signedOut.
func postStartRegistration(t *testing.T, err error, signedOut bool) (*startRegistrationResult, func(string)) {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	logger, logs := newBufferLogger()
	secret := mustTestSecret(t)
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	res := &startRegistrationResult{
		exec: &stubStartRegistrationExec{err: err, out: twofactor.StartRegistrationOutput{
			Secret: secret, RegistrationURI: totp.NewRegistrationURI(secret, testAliceEmail),
		}},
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
	h := handler.NewTwoFactorHandler(res.exec, nil, nil, nil, mp, logger)
	h.StartRegistration(res.rec, httptest.NewRequestWithContext(ctx, http.MethodPost, startRegistrationPath, nil))
	return res, func(result string) { assertCountedOnce(t, reader, metricEnablements, result) }
}

func TestTwoFactorHandler_StartRegistration_returnsSecretAndURIOfSession(t *testing.T) {
	res, assertCounted := postStartRegistration(t, nil, false)

	if res.rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", res.rec.Code, res.rec.Body)
	}
	var body struct {
		Secret     string `json:"secret"`
		OtpauthURI string `json:"otpauthUri"`
	}
	if err := json.Unmarshal(res.rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if want := res.exec.out.Secret.Base32(); body.Secret != want {
		t.Errorf("secret = %q, want %q", body.Secret, want)
	}
	if want := res.exec.out.RegistrationURI.Value(); body.OtpauthURI != want {
		t.Errorf("otpauthUri = %q, want %q", body.OtpauthURI, want)
	}
	if res.exec.in.User.ID() != res.user.ID() || res.exec.in.Session.ID() != res.sess.ID() {
		t.Error("use case did not receive the user and session of the context")
	}
	assertCounted("registration_started")
}

func TestTwoFactorHandler_StartRegistration_mapsErrors(t *testing.T) {
	const (
		passwordRequiredBody = `{"code":"CONFLICT","message":"Set a password before enabling two-factor authentication",` +
			`"details":[{"field":"","code":"PASSWORD_REQUIRED",` +
			`"message":"Set a password before enabling two-factor authentication"}]}`
		alreadyEnabledBody = `{"code":"CONFLICT","message":"Two-factor authentication is already enabled",` +
			`"details":[{"field":"","code":"TWO_FACTOR_ALREADY_ENABLED",` +
			`"message":"Two-factor authentication is already enabled"}]}`
	)
	cases := []struct {
		name   string
		err    error
		status int
		body   string
		result string
	}{
		{caseReauthExpired, fmt.Errorf("wrap: %w", authuc.ErrReauthRequired),
			http.StatusForbidden, reauthRequiredBody, resultReauthRequired},
		{caseNoPassword, fmt.Errorf("wrap: %w", totpregistration.ErrPasswordRequired),
			http.StatusConflict, passwordRequiredBody, "conflict_password_required"},
		{"already enabled", fmt.Errorf("wrap: %w", twofactorcredential.ErrTwoFactorAlreadyEnabled),
			http.StatusConflict, alreadyEnabledBody, "conflict_already_enabled"},
		{caseUserDeleted, fmt.Errorf("wrap: %w", user.ErrUserNotFound),
			http.StatusUnauthorized, accountUnauthorizedBody, resultUnauthorized},
		{caseSessionDeleted, fmt.Errorf("wrap: %w", session.ErrSessionNotFound),
			http.StatusUnauthorized, accountUnauthorizedBody, resultUnauthorized},
		{caseUnexpectedFailure, errUnexpected,
			http.StatusInternalServerError, accountInternalBody, resultErrorInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, assertCounted := postStartRegistration(t, tc.err, false)

			if res.rec.Code != tc.status {
				t.Errorf("status = %d, want %d", res.rec.Code, tc.status)
			}
			assertJSONBody(t, res.rec, tc.body)
			assertCounted(tc.result)
		})
	}
}

func TestTwoFactorHandler_StartRegistration_withoutSessionInContext_returns401(t *testing.T) {
	res, assertCounted := postStartRegistration(t, nil, true)

	if res.rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", res.rec.Code)
	}
	assertJSONBody(t, res.rec, accountUnauthorizedBody)
	if res.exec.calls != 0 {
		t.Errorf("use case calls = %d, want 0", res.exec.calls)
	}
	assertCounted(resultUnauthorized)
}

func TestTwoFactorHandler_StartRegistration_doesNotLogSecret(t *testing.T) {
	for _, err := range []error{nil, errUnexpected, authuc.ErrReauthRequired} {
		res, _ := postStartRegistration(t, err, false)

		logs := res.logs.String()
		for _, secret := range []string{res.exec.out.Secret.Base32(), res.exec.out.RegistrationURI.Value()} {
			if strings.Contains(logs, secret) {
				t.Errorf("logs for err=%v contain the secret:\n%s", err, logs)
			}
		}
	}
}
