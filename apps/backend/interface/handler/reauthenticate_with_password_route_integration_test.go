//go:build integration

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const reauthTestWrongPassword = "WrongPass1!"

type reauthRouteResult struct {
	code int
	body string
}

func postReauthRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie, password string) reauthRouteResult {
	t.Helper()
	req := postJSON(t, reauthPath, map[string]string{fieldPassword: password})
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return reauthRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
}

func reauthenticatedAt(t *testing.T, cookie *http.Cookie) *time.Time {
	t.Helper()
	var at *time.Time
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT reauthenticated_at FROM sessions WHERE token_hash = $1",
		session.NewToken(cookie.Value).Hash().String()).Scan(&at); err != nil {
		t.Fatalf("query reauthenticated_at: %v", err)
	}
	return at
}

func execRouteTestSQL(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := routeTestPool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func accountLockedEmailCount(t *testing.T, email string) int {
	t.Helper()
	return len(queryStrings(t, `
		SELECT n.id::text FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'account_locked'`, email))
}

func TestRoute_ReauthenticateWithPassword_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	if got := postReauthRoute(t, buildRouteTestRouter(), nil, testPassword); got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_ReauthenticateWithPassword_correctPassword_marksOnlyCurrentSession(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "reauth@ex.com"
	other := signupAndGetCookie(t, router, "reauth-other@ex.com")
	otherDevice := signupAndGetCookie(t, router, email)
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginRequest(t, email))
	var current *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			current = c
		}
	}
	if current == nil {
		t.Fatalf("no session cookie in login response: %d", loginRec.Code)
	}
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 3")

	got := postReauthRoute(t, router, current, testPassword)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	if at := reauthenticatedAt(t, current); at == nil || time.Since(*at).Abs() > time.Minute {
		t.Errorf("reauthenticated_at = %v, want about now", at)
	}
	if n := userLockState(t, email).failedCount; n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
	for name, c := range map[string]*http.Cookie{"other device": otherDevice, "other user": other} {
		if at := reauthenticatedAt(t, c); at != nil {
			t.Errorf("%s: reauthenticated_at = %v, want nil", name, at)
		}
	}
	if n := userLockState(t, "reauth-other@ex.com").failedCount; n != 3 {
		t.Errorf("other user: failed_login_count = %d, want 3 unchanged", n)
	}
}

func TestRoute_ReauthenticateWithPassword_fifthFailure_locksAndRejectsCorrectPassword(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "reauth-lock@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	mismatch := reauthRouteResult{
		code: http.StatusBadRequest,
		body: `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
			`{"field":"password","code":"PASSWORD_MISMATCH","message":"Password is incorrect"}]}`,
	}

	for i := range user.MaxFailedLoginAttempts {
		if n := userLockState(t, email).failedCount; n != i {
			t.Fatalf("failed_login_count before attempt %d = %d, want %d", i+1, n, i)
		}
		if got := postReauthRoute(t, router, cookie, reauthTestWrongPassword); got != mismatch {
			t.Fatalf("attempt %d = %+v, want %+v", i+1, got, mismatch)
		}
	}

	locked := userLockState(t, email)
	if locked.lockedUntil == nil || !locked.lockedUntil.After(time.Now()) {
		t.Fatalf("locked_until = %v, want a future time", locked.lockedUntil)
	}
	if got := postReauthRoute(t, router, cookie, testPassword); got != mismatch {
		t.Errorf("locked response = %+v, want the same as a wrong password %+v", got, mismatch)
	}
	if at := reauthenticatedAt(t, cookie); at != nil {
		t.Errorf("reauthenticated_at = %v, want nil", at)
	}
	if after := userLockState(t, email); !after.lockedUntil.Equal(*locked.lockedUntil) || after.failedCount != 0 {
		t.Errorf("lock state = %+v, want %+v unchanged", after, locked)
	}
	if n := accountLockedEmailCount(t, email); n != 1 {
		t.Errorf("account_locked emails = %d, want 1", n)
	}
}

func TestRoute_ReauthenticateWithPassword_passwordlessAccount_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupAndGetCookie(t, router, "reauth-sso@ex.com")
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL")

	got := postReauthRoute(t, router, cookie, testPassword)

	want := reauthRouteResult{
		code: http.StatusConflict,
		body: `{"code":"CONFLICT","message":"Account has no password","details":[` +
			`{"field":"","code":"PASSWORD_NOT_SET","message":"Account has no password"}]}`,
	}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if at := reauthenticatedAt(t, cookie); at != nil {
		t.Errorf("reauthenticated_at = %v, want nil", at)
	}
}
