//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
	"github.com/Haya372/ai-trial/backend/domain/session"
	authuc "github.com/Haya372/ai-trial/backend/usecase/auth"
)

func TestRoute_Login_validCredentials_returns200_and_new_session_in_DB(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	signupAndGetCookie(t, router, "login@ex.com")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, loginRequest(t, "login@ex.com"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Status string `json:"status"`
		Email  string `json:"email"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Status != string(authuc.LoginStatusLoggedIn) || body.Email != "login@ex.com" {
		t.Errorf("body = %s, want status logged_in with the user fields", rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			assertSessionExistsInDB(t, c.Value)
			var via string
			if err := routeTestPool.QueryRow(context.Background(),
				"SELECT issued_via FROM sessions WHERE token_hash = $1", securetoken.Hash(c.Value)).Scan(&via); err != nil {
				t.Fatalf("query issued_via: %v", err)
			}
			if via != string(session.IssuedViaPassword) {
				t.Errorf("issued_via = %q, want password", via)
			}
			return
		}
	}
	t.Error("no session cookie in login response")
}

func countRouteTestRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// A matching password for an account with two-factor authentication only
// starts the second step: no session, and the counted failures stay
// (SPEC-016).
func TestRoute_Login_twoFactorEnabled_issuesChallengeWithoutSession(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "login-2fa@ex.com", "login-2fa-other@ex.com"
	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, email))
	otherID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, otherEmail))
	enableRouteTestTwoFactor(t, userID)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 3")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, loginRequest(t, email))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"two_factor_required"}` {
		t.Errorf("body = %s, want only status two_factor_required", got)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "two_factor" || cookies[0].MaxAge != 300 {
		t.Fatalf("cookies = %v, want only two_factor with Max-Age=300", cookies)
	}
	var challengeUser string
	var lifetimeSeconds int
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT user_id::text, EXTRACT(EPOCH FROM expires_at - created_at)::int"+
			" FROM two_factor_challenges WHERE token_hash = $1",
		securetoken.Hash(cookies[0].Value)).Scan(&challengeUser, &lifetimeSeconds); err != nil {
		t.Fatalf("query challenge: %v", err)
	}
	if challengeUser != userID {
		t.Errorf("challenge user_id = %s, want %s", challengeUser, userID)
	}
	if lifetimeSeconds != 300 {
		t.Errorf("challenge lifetime = %ds, want 300s", lifetimeSeconds)
	}
	if n := countRouteTestRows(t, "SELECT count(*) FROM two_factor_challenges WHERE user_id = $1", otherID); n != 0 {
		t.Errorf("other user's challenges = %d, want 0", n)
	}
	// Only the session the signup opened.
	if n := countRouteTestRows(t, "SELECT count(*) FROM sessions WHERE user_id = $1", userID); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
	if got := userLockState(t, email).failedCount; got != 3 {
		t.Errorf("failed_login_count = %d, want 3 until the second step succeeds", got)
	}
}

// The 401 must not tell whether two-factor authentication is enabled.
func TestRoute_Login_twoFactorEnabled_wrongPasswordAnswersSame401(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, plainEmail = "login-2fa-wrong@ex.com", "login-plain-wrong@ex.com"
	enableRouteTestTwoFactor(t, getUserIDFromCookie(t, router, signupAndGetCookie(t, router, email)))
	signupAndGetCookie(t, router, plainEmail)

	enabled := postLogin(t, router, email, lockTestWrongPassword)
	plain := postLogin(t, router, plainEmail, lockTestWrongPassword)

	if enabled.code != http.StatusUnauthorized || enabled != plain {
		t.Errorf("with two-factor = %+v, without = %+v, want the same 401", enabled, plain)
	}
	if n := countRouteTestRows(t, "SELECT count(*) FROM two_factor_challenges"); n != 0 {
		t.Errorf("challenges = %d, want 0", n)
	}
}

func TestRoute_Login_errorCases(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	// pre-create user for wrong password test
	signupAndGetCookie(t, router, "wp@ex.com")

	tests := []struct {
		name     string
		reqFn    func() *http.Request
		wantCode int
	}{
		{
			name: "wrong password returns 401",
			reqFn: func() *http.Request {
				return postJSON(t, "/auth/login", map[string]string{
					fieldEmail: "wp@ex.com", fieldPassword: "WrongPass1!",
				})
			},
			wantCode: http.StatusUnauthorized,
		},
		{
			name:     "unknown email returns 401",
			reqFn:    func() *http.Request { return loginRequest(t, "nobody@ex.com") },
			wantCode: http.StatusUnauthorized,
		},
		{
			// "a@b" passes the OpenAPI email format but fails the domain email check.
			name: "invalid email format returns 400",
			reqFn: func() *http.Request {
				return postJSON(t, "/auth/login", map[string]string{
					fieldEmail: "a@b", fieldPassword: testPassword,
				})
			},
			wantCode: http.StatusBadRequest,
		},
		{
			name: "invalid JSON returns 400",
			reqFn: func() *http.Request {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/login",
					strings.NewReader("not json"))
				req.Header.Set("Content-Type", "application/json")
				return req
			},
			wantCode: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if code := responseCode(t, router, tt.reqFn()); code != tt.wantCode {
				t.Fatalf("expected %d, got %d", tt.wantCode, code)
			}
		})
	}
}

const lockTestAttempts = 5

func TestRoute_Login_fifthFailure_locksAccountAndRejectsCorrectPassword(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "lock@ex.com"
	signupAndGetCookie(t, router, email)

	var mismatch loginResult
	for i := range lockTestAttempts {
		mismatch = postLogin(t, router, email, lockTestWrongPassword)
		if mismatch.code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, mismatch.code)
		}
	}

	state := userLockState(t, email)
	if state.failedCount != 0 {
		t.Errorf("failed_login_count = %d, want 0 after locking", state.failedCount)
	}
	if state.lockedUntil == nil || !state.lockedUntil.After(time.Now()) {
		t.Errorf("locked_until = %v, want a future time", state.lockedUntil)
	}
	urls := lockEmails(t, email)
	if len(urls) != 1 || urls[0] != routeTestWebAppOrigin+"/password-reset/request" {
		t.Errorf("account_locked emails = %v, want one with the reset request URL", urls)
	}

	sessionsBefore := sessionCountFor(t, email)
	locked := postLogin(t, router, email, testPassword)
	if locked != mismatch {
		t.Errorf("locked login response = %+v, want the same as a wrong password %+v", locked, mismatch)
	}
	if got := sessionCountFor(t, email); got != sessionsBefore {
		t.Errorf("sessions = %d, want %d: a locked account must not get a session", got, sessionsBefore)
	}
	if got := len(lockEmails(t, email)); got != 1 {
		t.Errorf("account_locked emails = %d, want 1: a locked attempt must not send another", got)
	}
}

// userRowVersion returns the row's xmin, which every UPDATE changes even when
// it writes the same values.
func userRowVersion(t *testing.T, email string) string {
	t.Helper()
	var xmin string
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT xmin::text FROM users WHERE email = $1", email).Scan(&xmin); err != nil {
		t.Fatalf("query users row xmin: %v", err)
	}
	return xmin
}

// An account created by SSO has no password (SPEC-012). Its login is
// rejected with the same response as a wrong password, and the failure is
// neither counted nor allowed to lock the account.
func TestRoute_Login_passwordlessAccount_rejectsWithoutCountingFailure(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "sso-only@ex.com"
	signupAndGetCookie(t, router, email)
	const failedCount = lockTestAttempts - 1
	if _, err := routeTestPool.Exec(context.Background(),
		"UPDATE users SET password_hash = NULL, failed_login_count = $2 WHERE email = $1",
		email, failedCount); err != nil {
		t.Fatalf("drop password: %v", err)
	}
	const withPasswordEmail = "has-password@ex.com"
	signupAndGetCookie(t, router, withPasswordEmail)
	mismatch := postLogin(t, router, withPasswordEmail, lockTestWrongPassword)
	if mismatch.code != http.StatusUnauthorized {
		t.Fatalf("wrong password: expected 401, got %d: %s", mismatch.code, mismatch.body)
	}
	sessionsBefore := sessionCountFor(t, email)
	versionBefore := userRowVersion(t, email)

	for _, password := range []string{testPassword, lockTestWrongPassword} {
		if got := postLogin(t, router, email, password); got != mismatch {
			t.Errorf("login with %q = %+v, want the same as a wrong password %+v", password, got, mismatch)
		}
	}

	// Writing back the same values would leave the columns below unchanged,
	// so the row version is what shows the users row was not updated.
	if got := userRowVersion(t, email); got != versionBefore {
		t.Errorf("users row xmin = %s, want %s: the row must not be updated", got, versionBefore)
	}
	state := userLockState(t, email)
	if state.failedCount != failedCount {
		t.Errorf("failed_login_count = %d, want %d unchanged", state.failedCount, failedCount)
	}
	if state.lockedUntil != nil {
		t.Errorf("locked_until = %v, want nil", state.lockedUntil)
	}
	if got := sessionCountFor(t, email); got != sessionsBefore {
		t.Errorf("sessions = %d, want %d", got, sessionsBefore)
	}
	if got := lockEmails(t, email); len(got) != 0 {
		t.Errorf("account_locked emails = %v, want none", got)
	}
}

func TestRoute_Login_success_resetsFailureCount(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "reset-count@ex.com"
	signupAndGetCookie(t, router, email)

	for range 2 {
		postLogin(t, router, email, lockTestWrongPassword)
	}
	if got := userLockState(t, email).failedCount; got != 2 {
		t.Fatalf("failed_login_count = %d, want 2 before the successful login", got)
	}

	if res := postLogin(t, router, email, testPassword); res.code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.code, res.body)
	}
	if got := userLockState(t, email).failedCount; got != 0 {
		t.Errorf("failed_login_count = %d, want 0", got)
	}
}

// Concurrent failures serialize on the users row lock, so exactly one of
// them crosses the threshold and requests the email.
func TestRoute_Login_concurrentFailures_requestOneLockEmail(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "concurrent@ex.com"
	signupAndGetCookie(t, router, email)

	const workers = 10
	codes := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, postJSON(t, "/auth/login", map[string]string{
				fieldEmail: email, fieldPassword: lockTestWrongPassword,
			}))
			codes[i] = rec.Code
		})
	}
	wg.Wait()

	for i, code := range codes {
		if code != http.StatusUnauthorized {
			t.Errorf("request %d: expected 401, got %d", i, code)
		}
	}
	if got := len(lockEmails(t, email)); got != 1 {
		t.Errorf("account_locked emails = %d, want 1", got)
	}
	if state := userLockState(t, email); state.lockedUntil == nil {
		t.Error("locked_until = nil, want the account locked")
	}
}
