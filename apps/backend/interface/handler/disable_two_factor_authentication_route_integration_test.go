//go:build integration

package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
)

// enabledTwoFactor is a user whose two-factor authentication was enabled
// through the repository, with what the user would hold to disable it.
type enabledTwoFactor struct {
	userID string
	secret totp.Secret
	codes  []twofactorcredential.PlainRecoveryCode
}

func enableRouteTestTwoFactor(t *testing.T, userID string) enabledTwoFactor {
	t.Helper()
	keys, err := routeTestTwoFactorKeys()
	if err != nil {
		t.Fatalf("parse master keys: %v", err)
	}
	id := uuid.MustParse(userID)
	secret, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	enc, version, err := twofactorcrypto.NewSecretCipher(keys).Encrypt(id, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	cred, codes, err := twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID: id, EncryptedSecret: enc, KeyVersion: version, Now: time.Now(),
	}, twofactorcrypto.NewRecoveryCodeHasher(keys))
	if err != nil {
		t.Fatalf("Enable: %v", err)
	}
	repo := repository.NewTwoFactorCredentialRepository(routeTestPool, testTracerProvider)
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(t.Context(), func(ctx context.Context) error {
		return repo.Create(ctx, cred)
	}); err != nil {
		t.Fatalf("create credential: %v", err)
	}
	return enabledTwoFactor{userID: userID, secret: secret, codes: codes}
}

func (e enabledTwoFactor) currentCode(t *testing.T) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(e.secret.Base32(), time.Now(), pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

func deleteTwoFactorRoute(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, body map[string]string,
) passwordRouteResult {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, twoFactorPath, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return passwordRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
}

// insertRouteTestPendingTwoFactor stores a pending registration from the
// cookie's session and a pending second step for the user.
func insertRouteTestPendingTwoFactor(t *testing.T, userID string, cookie *http.Cookie) {
	t.Helper()
	execRouteTestSQL(t, `
		INSERT INTO totp_registrations (user_id, encrypted_secret, key_version, session_id, expires_at)
		SELECT $1, '\x00', 1, id, NOW() + INTERVAL '10 minutes' FROM sessions WHERE token_hash = $2`,
		userID, session.NewToken(cookie.Value).Hash().String())
	execRouteTestSQL(t, `
		INSERT INTO two_factor_challenges (token_hash, user_id, expires_at)
		VALUES (gen_random_uuid()::text, $1, NOW() + INTERVAL '5 minutes')`, userID)
}

func twoFactorRowCounts(t *testing.T, userID string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, table := range []string{
		tableTotpCredentials, tableRecoveryCodes, tableTotpRegistrations, tableTwoFactorChallenge,
	} {
		var n int
		if err := routeTestPool.QueryRow(t.Context(),
			"SELECT COUNT(*) FROM "+table+" WHERE user_id = $1", userID).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		counts[table] = n
	}
	return counts
}

func disabledEmailCount(t *testing.T, userID string) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(t.Context(), `
		SELECT COUNT(*) FROM email_notifications
		WHERE user_id = $1 AND kind = 'two_factor_disabled'
		  AND template_params->>'disabledAt' LIKE '% JST'
		  AND template_params->>'resetRequestUrl' = $2`,
		userID, routeTestWebAppOrigin+"/password-reset/request").Scan(&n); err != nil {
		t.Fatalf("count two_factor_disabled emails: %v", err)
	}
	return n
}

func assertTwoFactorRows(t *testing.T, userID string, want map[string]int) {
	t.Helper()
	got := twoFactorRowCounts(t, userID)
	for table, n := range want {
		if got[table] != n {
			t.Errorf("%s rows = %d, want %d", table, got[table], n)
		}
	}
}

const (
	tableTotpCredentials    = "user_totp_credentials"
	tableRecoveryCodes      = "user_recovery_codes"
	tableTotpRegistrations  = "totp_registrations"
	tableTwoFactorChallenge = "two_factor_challenges"
)

var (
	twoFactorEnabledRows  = map[string]int{tableTotpCredentials: 1, tableRecoveryCodes: 10}
	twoFactorDisabledRows = map[string]int{
		tableTotpCredentials: 0, tableRecoveryCodes: 0, tableTotpRegistrations: 0, tableTwoFactorChallenge: 0,
	}
)

func TestRoute_DisableTwoFactorAuthentication_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	got := deleteTwoFactorRoute(t, buildRouteTestRouter(), nil, map[string]string{fieldPassword: testPassword})

	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_DisableTwoFactorAuthentication_correctPasswordAndCode_disablesOnlyThatUser(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "disable-2fa@ex.com", "disable-2fa-other@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	otherCookie := signupAndGetCookie(t, router, otherEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	otherID := getUserIDFromCookie(t, router, otherCookie)
	enabled := enableRouteTestTwoFactor(t, userID)
	enableRouteTestTwoFactor(t, otherID)
	insertRouteTestPendingTwoFactor(t, userID, cookie)
	insertRouteTestPendingTwoFactor(t, otherID, otherCookie)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 3")

	got := deleteTwoFactorRoute(t, router, cookie,
		map[string]string{fieldPassword: testPassword, fieldCode: enabled.currentCode(t)})

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	assertTwoFactorRows(t, userID, twoFactorDisabledRows)
	assertTwoFactorRows(t, otherID, map[string]int{
		tableTotpCredentials: 1, tableRecoveryCodes: 10, tableTotpRegistrations: 1, tableTwoFactorChallenge: 1,
	})
	if n := userLockState(t, email).failedCount; n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
	if n := userLockState(t, otherEmail).failedCount; n != 3 {
		t.Errorf("other user: failed_login_count = %d, want 3 unchanged", n)
	}
	if n := disabledEmailCount(t, userID); n != 1 {
		t.Errorf("two_factor_disabled emails = %d, want 1", n)
	}
	if n := disabledEmailCount(t, otherID); n != 0 {
		t.Errorf("other user: two_factor_disabled emails = %d, want 0", n)
	}
	assertSessionExistsInDB(t, cookie.Value)
}

func TestRoute_DisableTwoFactorAuthentication_recoveryCode_disables(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupAndGetCookie(t, router, "disable-2fa-recovery@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	enabled := enableRouteTestTwoFactor(t, userID)

	got := deleteTwoFactorRoute(t, router, cookie,
		map[string]string{fieldPassword: testPassword, fieldCode: strings.ToUpper(enabled.codes[0].Display())})

	if got.code != http.StatusNoContent {
		t.Fatalf("response = %+v, want 204", got)
	}
	assertTwoFactorRows(t, userID, twoFactorDisabledRows)
}

// An SSO session disables with the password alone (SPEC-016).
func TestRoute_DisableTwoFactorAuthentication_ssoSession_disablesWithPasswordOnly(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupAndGetCookie(t, router, "disable-2fa-sso@ex.com")
	userID := getUserIDFromCookie(t, router, cookie)
	enableRouteTestTwoFactor(t, userID)
	execRouteTestSQL(t, "UPDATE sessions SET issued_via = 'sso' WHERE user_id = $1", userID)

	got := deleteTwoFactorRoute(t, router, cookie, map[string]string{fieldPassword: testPassword})

	if got.code != http.StatusNoContent {
		t.Fatalf("response = %+v, want 204", got)
	}
	assertTwoFactorRows(t, userID, twoFactorDisabledRows)
}

func TestRoute_DisableTwoFactorAuthentication_withoutCodeInPasswordSession_returns400AndCounts(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "disable-2fa-nocode@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	userID := getUserIDFromCookie(t, router, cookie)
	enableRouteTestTwoFactor(t, userID)

	got := deleteTwoFactorRoute(t, router, cookie, map[string]string{fieldPassword: testPassword})

	want := passwordRouteResult{code: http.StatusBadRequest, body: passwordOrCodeMismatchBody}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if n := userLockState(t, email).failedCount; n != 1 {
		t.Errorf("failed_login_count = %d, want 1", n)
	}
	assertTwoFactorRows(t, userID, twoFactorEnabledRows)
}

func TestRoute_DisableTwoFactorAuthentication_fifthFailure_locksAndRequestsLockEmail(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "disable-2fa-lock@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	userID := getUserIDFromCookie(t, router, cookie)
	enabled := enableRouteTestTwoFactor(t, userID)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 4 WHERE id = $1", userID)

	got := deleteTwoFactorRoute(t, router, cookie,
		map[string]string{fieldPassword: lockTestWrongPassword, fieldCode: enabled.currentCode(t)})

	want := passwordRouteResult{code: http.StatusBadRequest, body: passwordOrCodeMismatchBody}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if state := userLockState(t, email); state.lockedUntil == nil {
		t.Errorf("locked_until = nil, want the account locked")
	}
	if urls := lockEmails(t, email); len(urls) != 1 {
		t.Errorf("lock emails = %v, want one", urls)
	}
	assertSessionExistsInDB(t, cookie.Value)

	// Locked, even the right password and code are refused (SPEC-016).
	got = deleteTwoFactorRoute(t, router, cookie,
		map[string]string{fieldPassword: testPassword, fieldCode: enabled.currentCode(t)})
	if got != want {
		t.Errorf("locked: response = %+v, want %+v", got, want)
	}
	assertTwoFactorRows(t, userID, twoFactorEnabledRows)
}

// Another tab disabled it first: the wrong password is neither compared nor
// counted (SPEC-016).
func TestRoute_DisableTwoFactorAuthentication_notEnabled_returns409WithoutCounting(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "disable-2fa-conflict@ex.com"
	cookie := signupAndGetCookie(t, router, email)

	got := deleteTwoFactorRoute(t, router, cookie, map[string]string{fieldPassword: lockTestWrongPassword})

	want := passwordRouteResult{code: http.StatusConflict, body: twoFactorNotEnabledBody}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if n := userLockState(t, email).failedCount; n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
}
