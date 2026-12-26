//go:build integration

package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

const routeTestOtherIdentityProvider = "other"

type unlinkIdentityRouteResult struct {
	code int
	body string
}

func deleteIdentityRoute(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, provider string,
) unlinkIdentityRouteResult {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/auth/me/identities/"+provider, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return unlinkIdentityRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
}

func linkRouteTestIdentity(t *testing.T, email, provider string) {
	t.Helper()
	execRouteTestSQL(t, `INSERT INTO user_identities (user_id, provider, subject)
		SELECT id, $2, 'sub-' || $1 FROM users WHERE email = $1`, email, provider)
}

func identityProviders(t *testing.T, email string) []string {
	t.Helper()
	return queryStrings(t, `SELECT i.provider FROM user_identities i JOIN users u ON u.id = i.user_id
		WHERE u.email = $1 ORDER BY i.provider`, email)
}

func TestRoute_UnlinkIdentity_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	got := deleteIdentityRoute(t, buildRouteTestRouter(), nil, routeTestIdentityProvider)

	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

// Only the caller's identity at the provider is deleted: its other IdPs and
// another user's identity at the same IdP stay linked.
func TestRoute_UnlinkIdentity_reauthenticated_deletesOnlyThatIdentity(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "unlink@ex.com", "unlink-other@ex.com"
	cookie := signupReauthenticated(t, router, email)
	signupAndGetCookie(t, router, otherEmail)
	linkRouteTestIdentity(t, email, routeTestIdentityProvider)
	linkRouteTestIdentity(t, email, routeTestOtherIdentityProvider)
	linkRouteTestIdentity(t, otherEmail, routeTestIdentityProvider)

	got := deleteIdentityRoute(t, router, cookie, routeTestIdentityProvider)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	if got := identityProviders(t, email); len(got) != 1 || got[0] != routeTestOtherIdentityProvider {
		t.Errorf("identities = %v, want [%s]", got, routeTestOtherIdentityProvider)
	}
	if got := identityProviders(t, otherEmail); len(got) != 1 || got[0] != routeTestIdentityProvider {
		t.Errorf("other user's identities = %v, want [%s]", got, routeTestIdentityProvider)
	}
}

// A tab that has not reloaded since another tab unlinked the IdP still gets
// 204 (SPEC-014).
func TestRoute_UnlinkIdentity_notLinked_returns204(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupReauthenticated(t, router, "unlink-none@ex.com")

	got := deleteIdentityRoute(t, router, cookie, routeTestIdentityProvider)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Errorf("response = %+v, want 204 without a body", got)
	}
}

func TestRoute_UnlinkIdentity_notReauthenticated_returns403(t *testing.T) {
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
			const email = "unlink-reauth@ex.com"
			cookie := signupAndGetCookie(t, router, email)
			linkRouteTestIdentity(t, email, routeTestIdentityProvider)
			execRouteTestSQL(t, tt.sql)

			got := deleteIdentityRoute(t, router, cookie, routeTestIdentityProvider)

			if got.code != http.StatusForbidden || got.body != reauthRequiredBody {
				t.Errorf("response = %+v, want 403 %s", got, reauthRequiredBody)
			}
			if got := identityProviders(t, email); len(got) != 1 {
				t.Errorf("identities = %v, want the identity kept", got)
			}
		})
	}
}

func TestRoute_UnlinkIdentity_unknownProvider_returns400(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie := signupReauthenticated(t, router, "unlink-unknown@ex.com")

	got := deleteIdentityRoute(t, router, cookie, "unknown")

	want := `{"code":"VALIDATION_ERROR","message":"Unknown identity provider","details":[]}`
	if got.code != http.StatusBadRequest || got.body != want {
		t.Errorf("response = %+v, want 400 %s", got, want)
	}
}

func TestRoute_UnlinkIdentity_withoutPassword_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "unlink-nopass@ex.com"
	cookie := signupReauthenticated(t, router, email)
	linkRouteTestIdentity(t, email, routeTestIdentityProvider)
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL WHERE email = $1", email)

	got := deleteIdentityRoute(t, router, cookie, routeTestIdentityProvider)

	want := `{"code":"CONFLICT","message":"Set a password before unlinking the identity","details":[` +
		`{"field":"","code":"PASSWORD_REQUIRED","message":"Set a password before unlinking the identity"}]}`
	if got.code != http.StatusConflict || got.body != want {
		t.Errorf("response = %+v, want 409 %s", got, want)
	}
	if got := identityProviders(t, email); len(got) != 1 {
		t.Errorf("identities = %v, want the identity kept", got)
	}
}
