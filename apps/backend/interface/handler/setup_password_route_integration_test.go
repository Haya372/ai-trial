//go:build integration

package handler_test

import (
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
)

func postSetupPasswordRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie) passwordRouteResult {
	t.Helper()
	return postPasswordRoute(t, router, setupPasswordPath, cookie, map[string]string{fieldNewPassword: testNewPassword})
}

func TestRoute_SetupPassword_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	if got := postSetupPasswordRoute(t, buildRouteTestRouter(), nil); got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_SetupPassword_reauthenticated_setsPasswordAndSignsOutOtherSessions(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "setup@ex.com", "setup-other@ex.com"
	otherDevice := signupAndGetCookie(t, router, email)
	current := loginAndGetCookie(t, router, email)
	otherUser := signupAndGetCookie(t, router, otherEmail)
	insertRouteTestEmailChangeRequest(t, email)
	insertRouteTestEmailChangeRequest(t, otherEmail)
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL WHERE email = $1", email)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'")
	before := sessionReauthenticatedAt(t, current)

	got := postSetupPasswordRoute(t, router, current)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	if at := sessionReauthenticatedAt(t, current); at == nil || !at.Equal(*before) {
		t.Errorf("reauthenticated_at = %v, want %v unchanged", at, before)
	}
	assertSessionNotExistsInDB(t, otherDevice.Value)
	assertSessionExistsInDB(t, otherUser.Value)
	if n := emailChangeRequestCount(t, email); n != 0 {
		t.Errorf("email change requests = %d, want 0", n)
	}
	if n := emailChangeRequestCount(t, otherEmail); n != 1 {
		t.Errorf("other user's email change requests = %d, want 1 unchanged", n)
	}
	if res := postLogin(t, router, email, testNewPassword); res.code != http.StatusOK {
		t.Errorf("login with the new password = %d %s, want 200", res.code, res.body)
	}
}

func TestRoute_SetupPassword_notReauthenticated_returns403(t *testing.T) {
	tests := []struct {
		name string
		sql  string
	}{
		{caseNeverReauthenticated, sqlClearReauthentication},
		{caseReauthExpired, sqlExpireReauthentication},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			const email = "setup-expired@ex.com"
			cookie := signupAndGetCookie(t, router, email)
			execRouteTestSQL(t, "UPDATE users SET password_hash = NULL")
			execRouteTestSQL(t, tt.sql)

			got := postSetupPasswordRoute(t, router, cookie)

			want := passwordRouteResult{
				code: http.StatusForbidden,
				body: reauthRequiredBody,
			}
			if got != want {
				t.Errorf("response = %+v, want %+v", got, want)
			}
			if res := postLogin(t, router, email, testNewPassword); res.code != http.StatusUnauthorized {
				t.Errorf("login with the new password = %d, want 401", res.code)
			}
		})
	}
}

func TestRoute_SetupPassword_passwordAlreadySet_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "setup-set@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW()")

	got := postSetupPasswordRoute(t, router, cookie)

	want := passwordRouteResult{
		code: http.StatusConflict,
		body: `{"code":"CONFLICT","message":"Account already has a password","details":[` +
			`{"field":"","code":"PASSWORD_ALREADY_SET","message":"Account already has a password"}]}`,
	}
	if got != want {
		t.Errorf("response = %+v, want %+v", got, want)
	}
	if res := postLogin(t, router, email, testPassword); res.code != http.StatusOK {
		t.Errorf("login with the original password = %d, want 200", res.code)
	}
}

func TestRoute_SetupPassword_deletesTwoFactorChallengesAndKeepsSettings(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "setup-2fa@ex.com", "setup-2fa-other@ex.com"
	current := signupAndGetCookie(t, router, email)
	signupAndGetCookie(t, router, otherEmail)
	seedRouteTestTwoFactor(t, email)
	seedRouteTestTwoFactor(t, otherEmail)
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL WHERE email = $1", email)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'")

	if got := postSetupPasswordRoute(t, router, current); got.code != http.StatusNoContent {
		t.Fatalf("response = %+v, want 204", got)
	}
	assertTwoFactorChallengesDeleted(t, email, otherEmail)
}
