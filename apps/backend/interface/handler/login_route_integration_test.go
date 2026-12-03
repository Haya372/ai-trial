//go:build integration

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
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
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			assertSessionExistsInDB(t, c.Value)
			return
		}
	}
	t.Error("no session cookie in login response")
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

const (
	lockTestWrongPassword = "WrongPass1!"
	lockTestAttempts      = 5
)

func lockEmails(t *testing.T, email string) []string {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), `
		SELECT n.template_params->>'resetRequestUrl'
		FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'account_locked'`, email)
	if err != nil {
		t.Fatalf("query lock emails: %v", err)
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		var url string
		if err := rows.Scan(&url); err != nil {
			t.Fatalf("scan lock email: %v", err)
		}
		urls = append(urls, url)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read lock emails: %v", err)
	}
	return urls
}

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
