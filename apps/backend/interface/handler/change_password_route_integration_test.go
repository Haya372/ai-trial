//go:build integration

package handler_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func postChangePasswordRoute(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, current, next string,
) passwordRouteResult {
	t.Helper()
	return postPasswordRoute(t, router, changePasswordPath, cookie,
		map[string]string{"currentPassword": current, fieldNewPassword: next})
}

func TestRoute_ChangePassword_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	got := postChangePasswordRoute(t, buildRouteTestRouter(), nil, testPassword, testNewPassword)
	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_ChangePassword_correctPassword_changesAndSignsOutOtherSessions(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "change@ex.com", "change-other@ex.com"
	otherDevice := signupAndGetCookie(t, router, email)
	current := loginAndGetCookie(t, router, email)
	otherUser := signupAndGetCookie(t, router, otherEmail)
	insertRouteTestEmailChangeRequest(t, email)
	insertRouteTestEmailChangeRequest(t, otherEmail)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 3")

	got := postChangePasswordRoute(t, router, current, testPassword, testNewPassword)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	assertSessionExistsInDB(t, current.Value)
	if at := sessionReauthenticatedAt(t, current); at == nil || time.Since(*at).Abs() > time.Minute {
		t.Errorf("reauthenticated_at = %v, want about now", at)
	}
	assertSessionNotExistsInDB(t, otherDevice.Value)
	assertSessionExistsInDB(t, otherUser.Value)
	if n := userLockState(t, email).failedCount; n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
	if n := userLockState(t, otherEmail).failedCount; n != 3 {
		t.Errorf("other user: failed_login_count = %d, want 3 unchanged", n)
	}
	if n := emailChangeRequestCount(t, email); n != 0 {
		t.Errorf("email change requests = %d, want 0", n)
	}
	if n := emailChangeRequestCount(t, otherEmail); n != 1 {
		t.Errorf("other user's email change requests = %d, want 1 unchanged", n)
	}
	if res := postLogin(t, router, email, testPassword); res.code != http.StatusUnauthorized {
		t.Errorf("login with the old password = %d, want 401", res.code)
	}
	if res := postLogin(t, router, email, testNewPassword); res.code != http.StatusOK {
		t.Errorf("login with the new password = %d %s, want 200", res.code, res.body)
	}
}

// The new password is checked first, so a wrong current password sent with
// it is not counted (SPEC-014).
func TestRoute_ChangePassword_invalidNewPasswordWithWrongCurrent_returns400WithoutCounting(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "change-invalid@ex.com"
	cookie := signupAndGetCookie(t, router, email)

	got := postChangePasswordRoute(t, router, cookie, lockTestWrongPassword, "Short1!")

	want := passwordRouteResult{code: http.StatusBadRequest, body: newPasswordTooShortBody}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if n := userLockState(t, email).failedCount; n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
}

func TestRoute_ChangePassword_wrongPassword_returns400AndCountsFailure(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "change-wrong@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	insertRouteTestEmailChangeRequest(t, email)

	got := postChangePasswordRoute(t, router, cookie, lockTestWrongPassword, testNewPassword)

	want := passwordRouteResult{
		code: http.StatusBadRequest,
		body: `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
			`{"field":"currentPassword","code":"PASSWORD_MISMATCH","message":"Password is incorrect"}]}`,
	}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if n := userLockState(t, email).failedCount; n != 1 {
		t.Errorf("failed_login_count = %d, want 1", n)
	}
	if n := emailChangeRequestCount(t, email); n != 1 {
		t.Errorf("email change requests = %d, want 1 unchanged", n)
	}
	if res := postLogin(t, router, email, testPassword); res.code != http.StatusOK {
		t.Errorf("login with the old password = %d, want 200", res.code)
	}
}

func TestRoute_ChangePassword_passwordlessAccount_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupAndGetCookie(t, router, "change-sso@ex.com")
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL")

	got := postChangePasswordRoute(t, router, cookie, testPassword, testNewPassword)

	want := passwordRouteResult{
		code: http.StatusConflict,
		body: `{"code":"CONFLICT","message":"Account has no password","details":[` +
			`{"field":"","code":"PASSWORD_NOT_SET","message":"Account has no password"}]}`,
	}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
}

func TestRoute_ChangePassword_deletesTwoFactorChallengesAndKeepsSettings(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "change-2fa@ex.com", "change-2fa-other@ex.com"
	current := signupAndGetCookie(t, router, email)
	signupAndGetCookie(t, router, otherEmail)
	seedRouteTestTwoFactor(t, email)
	seedRouteTestTwoFactor(t, otherEmail)

	got := postChangePasswordRoute(t, router, current, testPassword, testNewPassword)
	if got.code != http.StatusNoContent {
		t.Fatalf("response = %+v, want 204", got)
	}
	assertTwoFactorChallengesDeleted(t, email, otherEmail)
}
