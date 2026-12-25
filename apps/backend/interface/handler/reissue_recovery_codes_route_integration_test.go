//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	tfc "github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/domain/twofactortest"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

const reissueRecoveryCodesRoutePath = "/auth/me/two-factor-authentication/recovery-codes"

type reissueRouteResult struct {
	code  int
	body  string
	codes []string
}

func buildReissueRouteTestRouter(t *testing.T) (*chi.Mux, func(email string) (*http.Cookie, totp.Secret)) {
	t.Helper()
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	txMgr := db.NewPgxTxManager(routeTestPool)
	tfcRepo := repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider)
	cipher := twofactortest.Cipher{Current: 1}
	hasher := twofactortest.Hasher{Current: 1}
	templates, origin := newRouteTestEmailDeps()
	notifRepo := repository.NewEmailNotificationRepository(routeTestPool, testLogger, testTracerProvider)

	twoFactor := handler.NewTwoFactorHandler(
		authuc.NewReissueRecoveryCodesCommand(
			userRepo, tfcRepo, notifRepo, txMgr, usecase.RealClock{}, cipher, hasher, templates, origin,
		),
		testMeterProvider, testLogger,
	)
	signup := authuc.NewSignupCommand(userRepo, sessRepo, txMgr, usecase.RealClock{})
	login := newRouteTestLoginCommand(userRepo, sessRepo, txMgr)
	logout := authuc.NewLogoutCommand(sessRepo, txMgr)
	auth := handler.NewAuthHandler(signup, login, logout, testLogger)

	r := chi.NewRouter()
	r.Post("/auth/signup", auth.Signup)
	r.Post("/auth/login", auth.Login)
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).
		Post(reissueRecoveryCodesRoutePath, twoFactor.ReissueRecoveryCodes)

	// enableTwoFactorForEmail creates a two-factor credential for the user
	// (identified by email), stores it in the DB, and returns the TOTP secret.
	enableTwoFactorForEmail := func(email string) (*http.Cookie, totp.Secret) {
		t.Helper()
		cookie := signupAndGetCookie(t, r, email)

		var userIDStr string
		if err := routeTestPool.QueryRow(t.Context(),
			"SELECT id FROM users WHERE email = $1", email).Scan(&userIDStr); err != nil {
			t.Fatalf("lookup user id: %v", err)
		}
		secret, err := totp.GenerateSecret()
		if err != nil {
			t.Fatalf("GenerateSecret: %v", err)
		}
		userID := uuid.MustParse(userIDStr)
		enc, kv, err := cipher.Encrypt(userID, secret)
		if err != nil {
			t.Fatalf("encrypt: %v", err)
		}
		cred, _, err := tfc.Enable(tfc.EnableParams{
			UserID: userID, EncryptedSecret: enc, KeyVersion: kv,
			LastUsedTimeStep: 0, Now: time.Now().Truncate(time.Microsecond),
		}, hasher)
		if err != nil {
			t.Fatalf("Enable: %v", err)
		}
		if err := tfcRepo.Create(t.Context(), cred); err != nil {
			t.Fatalf("Create credential: %v", err)
		}
		return cookie, secret
	}
	return r, enableTwoFactorForEmail
}

func postReissueRoute(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, password, code string,
) reissueRouteResult {
	t.Helper()
	req := postJSON(t, reissueRecoveryCodesRoutePath, map[string]string{fieldPassword: password, "code": code})
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	res := reissueRouteResult{code: rec.Code, body: rec.Body.String()}
	if rec.Code == http.StatusOK {
		var parsed struct {
			RecoveryCodes []string `json:"recoveryCodes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		res.codes = parsed.RecoveryCodes
	}
	return res
}

// currentTOTPCode returns the current 6-digit TOTP code for the given secret,
// using the same defaults (SHA-1, 30 s, 6 digits) as the domain validator.
func currentTOTPCode(t *testing.T, secret totp.Secret) string {
	t.Helper()
	// pqtotp.GenerateCode uses SHA-1, 30 s period, 6 digits — the same defaults
	// as totp.validateOpts so a code generated here is accepted by VerifyCode.
	code, err := pqtotp.GenerateCode(secret.Base32(), time.Now())
	if err != nil {
		t.Fatalf("GenerateCode: %v", err)
	}
	return code
}

func TestRoute_ReissueRecoveryCodes_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	router, _ := buildReissueRouteTestRouter(t)

	got := postReissueRoute(t, router, nil, testPassword, "123456")

	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_ReissueRecoveryCodes_twoFactorNotEnabled_returns409(t *testing.T) {
	setupRouteTest(t)
	router, _ := buildReissueRouteTestRouter(t)
	cookie := signupAndGetCookie(t, router, "reissue-no2fa@ex.com")

	got := postReissueRoute(t, router, cookie, testPassword, "123456")

	if got.code != http.StatusConflict {
		t.Errorf("status = %d, want 409: %s", got.code, got.body)
	}
	const want = `{"code":"CONFLICT","message":"Two-factor authentication is not enabled","details":[` +
		`{"field":"","code":"TWO_FACTOR_NOT_ENABLED","message":"Two-factor authentication is not enabled"}]}`
	if strings.TrimSpace(got.body) != want {
		t.Errorf("body = %s\nwant %s", strings.TrimSpace(got.body), want)
	}
}

func TestRoute_ReissueRecoveryCodes_correctCredentials_returns10NewCodes(t *testing.T) {
	setupRouteTest(t)
	router, enable := buildReissueRouteTestRouter(t)
	const email = "reissue-ok@ex.com"
	cookie, secret := enable(email)

	got := postReissueRoute(t, router, cookie, testPassword, currentTOTPCode(t, secret))

	if got.code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", got.code, got.body)
	}
	if len(got.codes) != tfc.RecoveryCodeCount {
		t.Errorf("recoveryCodes = %d codes, want %d", len(got.codes), tfc.RecoveryCodeCount)
	}
	for i, c := range got.codes {
		if len(c) != 11 || c[5] != '-' {
			t.Errorf("recoveryCodes[%d] = %q, want xxxxx-xxxxx format", i, c)
		}
	}
}

func TestRoute_ReissueRecoveryCodes_wrongPassword_returns400AndCountsFailure(t *testing.T) {
	setupRouteTest(t)
	router, enable := buildReissueRouteTestRouter(t)
	const email = "reissue-wrong@ex.com"
	cookie, secret := enable(email)

	got := postReissueRoute(t, router, cookie, lockTestWrongPassword, currentTOTPCode(t, secret))

	if got.code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", got.code, got.body)
	}
	const want = `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
		`{"field":"","code":"PASSWORD_OR_CODE_MISMATCH","message":"Password or code is incorrect"}]}`
	if strings.TrimSpace(got.body) != want {
		t.Errorf("body = %s\nwant %s", strings.TrimSpace(got.body), want)
	}
	if n := userLockState(t, email).failedCount; n != 1 {
		t.Errorf("failed_login_count = %d, want 1", n)
	}
}

func TestRoute_ReissueRecoveryCodes_userIsolation_codesNotSharedAcrossUsers(t *testing.T) {
	setupRouteTest(t)
	router, enable := buildReissueRouteTestRouter(t)
	const emailA = "reissue-a@ex.com"
	const emailB = "reissue-b@ex.com"
	cookieA, secretA := enable(emailA)
	_, _ = enable(emailB)

	got := postReissueRoute(t, router, cookieA, testPassword, currentTOTPCode(t, secretA))

	if got.code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", got.code, got.body)
	}
	if len(got.codes) != tfc.RecoveryCodeCount {
		t.Errorf("recoveryCodes = %d codes, want %d", len(got.codes), tfc.RecoveryCodeCount)
	}
	// User B's codes must remain unchanged.
	var countB int
	var userIDStrB string
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT id FROM users WHERE email = $1", emailB).Scan(&userIDStrB); err != nil {
		t.Fatalf("lookup user B id: %v", err)
	}
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1", userIDStrB).Scan(&countB); err != nil {
		t.Fatalf("count user B codes: %v", err)
	}
	if countB != tfc.RecoveryCodeCount {
		t.Errorf("user B recovery code count = %d, want %d", countB, tfc.RecoveryCodeCount)
	}
}
