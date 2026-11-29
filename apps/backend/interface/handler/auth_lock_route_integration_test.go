//go:build integration

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	lockTestWrongPassword = "WrongPass1!"
	lockTestAttempts      = 5
)

type loginResult struct {
	code int
	body string
}

func postLogin(t *testing.T, router *chi.Mux, email, password string) loginResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, authBody(t, http.MethodPost, "/auth/login", map[string]string{
		fieldEmail: email, fieldPassword: password,
	}))
	return loginResult{code: rec.Code, body: rec.Body.String()}
}

type lockState struct {
	failedCount int
	lockedUntil *time.Time
}

func userLockState(t *testing.T, email string) lockState {
	t.Helper()
	var s lockState
	err := routeTestPool.QueryRow(context.Background(),
		"SELECT failed_login_count, locked_until FROM users WHERE email = $1", email).
		Scan(&s.failedCount, &s.lockedUntil)
	if err != nil {
		t.Fatalf("query user lock state: %v", err)
	}
	return s
}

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

func sessionCountFor(t *testing.T, email string) int {
	t.Helper()
	var n int
	err := routeTestPool.QueryRow(context.Background(), `
		SELECT COUNT(*) FROM sessions s JOIN users u ON u.id = s.user_id WHERE u.email = $1`, email).Scan(&n)
	if err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return n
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
			router.ServeHTTP(rec, authBody(t, http.MethodPost, "/auth/login", map[string]string{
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
