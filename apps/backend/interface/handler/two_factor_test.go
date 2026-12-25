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
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Haya372/ai-trial/backend/domain"
	"github.com/Haya372/ai-trial/backend/domain/session/sessiontest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/domain/user"
	"github.com/Haya372/ai-trial/backend/interface/ctxkey"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const (
	reissueRecoveryCodesPath     = "/auth/me/two-factor-authentication/recovery-codes"
	reissueBody                  = `{"password":"SecurePass1!","code":"123456"}`
	metricTwoFactorReissuances   = "two_factor_recovery_code_reissuances_total"
	caseNoTwoFactor              = "two-factor not enabled"
	resultPasswordOrCodeMismatch = "password_or_code_mismatch"
)

type stubReissueExec struct {
	calls int
	in    authuc.ReissueRecoveryCodesInput
	out   authuc.ReissueRecoveryCodesOutput
	err   error
}

func (s *stubReissueExec) Execute(
	_ context.Context,
	in authuc.ReissueRecoveryCodesInput,
) (authuc.ReissueRecoveryCodesOutput, error) {
	s.calls++
	s.in = in
	return s.out, s.err
}

type reissueTest struct {
	exec   *stubReissueExec
	reader *sdkmetric.ManualReader
	user   user.User
	rec    *httptest.ResponseRecorder
}

func postReissueRecoveryCodes(
	t *testing.T,
	body string,
	out authuc.ReissueRecoveryCodesOutput,
	execErr error,
) *reissueTest {
	t.Helper()
	reader, mp := newSSOLinkTestMeter(t)
	u := user.NewWithoutPassword(uuid.New(), user.Email(testAliceEmail), "Alice")
	rt := &reissueTest{
		exec:   &stubReissueExec{out: out, err: execErr},
		reader: reader,
		user:   u,
		rec:    httptest.NewRecorder(),
	}
	sess := sessiontest.New(t, uuid.New(), u.ID(), time.Now().Add(time.Hour))
	ctx := context.WithValue(t.Context(), ctxkey.User, u)
	ctx = context.WithValue(ctx, ctxkey.Session, sess)
	handler.NewTwoFactorHandler(nil, nil, rt.exec, nil, mp, testLogger).ReissueRecoveryCodes(
		rt.rec,
		httptest.NewRequestWithContext(ctx, http.MethodPost, reissueRecoveryCodesPath, strings.NewReader(body)),
	)
	return rt
}

// makePlainCodes issues real PlainRecoveryCodes using the domain model.
func makePlainCodes(t *testing.T) []tfc.PlainRecoveryCode {
	t.Helper()
	cipher := twofactortest.Cipher{Current: 1}
	hasher := twofactortest.Hasher{Current: 1}
	userID := uuid.New()
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	enc, kv, err := cipher.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	cred, _, err := tfc.Enable(tfc.EnableParams{
		UserID: userID, EncryptedSecret: enc, KeyVersion: kv,
		LastUsedTimeStep: 0, Now: time.Now(),
	}, hasher)
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	_, plains, err := cred.ReissueRecoveryCodes(hasher, time.Now())
	if err != nil {
		t.Fatalf("ReissueRecoveryCodes: %v", err)
	}
	return plains
}

func TestTwoFactorHandler_ReissueRecoveryCodes_success_returns200WithDisplayCodes(t *testing.T) {
	plains := makePlainCodes(t)
	rt := postReissueRecoveryCodes(t, reissueBody, authuc.ReissueRecoveryCodesOutput{RecoveryCodes: plains}, nil)

	if rt.rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rt.rec.Code, rt.rec.Body.String())
	}
	body := strings.TrimSpace(rt.rec.Body.String())
	for i, p := range plains {
		if !strings.Contains(body, p.Display()) {
			t.Errorf("recoveryCodes[%d] = %q not found in body: %s", i, p.Display(), body)
		}
	}
	// Each code must be in xxxxx-xxxxx form (10 chars with a hyphen in the middle).
	for i, p := range plains {
		d := p.Display()
		if len(d) != 11 || d[5] != '-' {
			t.Errorf("recoveryCodes[%d] = %q, want xxxxx-xxxxx format", i, d)
		}
	}
	assertCountedOnce(t, rt.reader, metricTwoFactorReissuances, "reissued")
}

func TestTwoFactorHandler_ReissueRecoveryCodes_errors(t *testing.T) {
	const (
		mismatchBody = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
			`{"field":"","code":"PASSWORD_OR_CODE_MISMATCH","message":"Password or code is incorrect"}]}`
		notEnabledBody = `{"code":"CONFLICT","message":"Two-factor authentication is not enabled","details":[` +
			`{"field":"","code":"TWO_FACTOR_NOT_ENABLED","message":"Two-factor authentication is not enabled"}]}`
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
		{"empty fields", &domain.ValidationError{}, http.StatusBadRequest,
			validationFailedBody, resultErrorValidation},
		{"wrong password", fmt.Errorf("compare password: %w", user.ErrPasswordMismatch),
			http.StatusBadRequest, mismatchBody, resultPasswordOrCodeMismatch},
		{"wrong code", tfc.ErrTotpCodeMismatch, http.StatusBadRequest,
			mismatchBody, resultPasswordOrCodeMismatch},
		{"account locked", authuc.ErrAccountLocked, http.StatusBadRequest,
			mismatchBody, resultPasswordOrCodeMismatch},
		{caseNoTwoFactor, tfc.ErrTwoFactorNotEnabled, http.StatusConflict,
			notEnabledBody, "conflict_not_enabled"},
		{"user deleted", user.ErrUserNotFound, http.StatusUnauthorized,
			unauthorizedBody, "unauthorized"},
		{caseUnexpectedFailure, errUnexpected, http.StatusInternalServerError,
			internalBody, resultErrorInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt := postReissueRecoveryCodes(t, reissueBody, authuc.ReissueRecoveryCodesOutput{}, tt.err)

			if rt.rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rt.rec.Code, tt.wantStatus)
			}
			if got := strings.TrimSpace(rt.rec.Body.String()); got != tt.wantBody {
				t.Errorf("body = %s\nwant %s", got, tt.wantBody)
			}
			assertCountedOnce(t, rt.reader, metricTwoFactorReissuances, tt.wantResult)
		})
	}
}

func TestTwoFactorHandler_ReissueRecoveryCodes_invalidJSON_returns400(t *testing.T) {
	rt := postReissueRecoveryCodes(t, "not json", authuc.ReissueRecoveryCodesOutput{}, nil)

	if rt.rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rt.rec.Code)
	}
	if rt.exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", rt.exec.calls)
	}
	assertCountedOnce(t, rt.reader, metricTwoFactorReissuances, resultErrorValidation)
}

func TestTwoFactorHandler_ReissueRecoveryCodes_notAuthenticated_returns401(t *testing.T) {
	_, mp := newSSOLinkTestMeter(t)
	exec := &stubReissueExec{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(
		t.Context(), http.MethodPost, reissueRecoveryCodesPath, strings.NewReader(reissueBody),
	)
	handler.NewTwoFactorHandler(nil, nil, exec, nil, mp, testLogger).ReissueRecoveryCodes(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
	if exec.calls != 0 {
		t.Errorf("Execute() called %d times, want 0", exec.calls)
	}
}
