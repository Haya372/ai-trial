//go:build integration

package handler_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	accountuc "github.com/Haya372/ai-trial/backend/usecase/account"
)

func buildAccountTestRouter() *chi.Mux {
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	qs := repository.NewAccountQueryRepository(routeTestPool, testTracerProvider)
	h := handler.NewAccountHandler(accountuc.NewGetAccountQuery(qs, usecase.RealClock{}), testLogger)

	r := buildRouteTestRouter()
	r.With(mw.RequireAuth(sessRepo, userRepo, testLogger)).Get(testAccountPath, h.GetAccount)
	return r
}

func getAccountRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testAccountPath, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	return rec
}

func TestRoute_GetAccount_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, testAccountPath, nil)
	rec := httptest.NewRecorder()
	buildAccountTestRouter().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	assertJSONBody(t, rec, `{"code": "UNAUTHORIZED", "message": "Authentication required"}`)
}

func TestRoute_GetAccount_passwordAccountWithoutIdentities_excludesOtherUsersIdentities(t *testing.T) {
	setupRouteTest(t)
	router := buildAccountTestRouter()
	cookie := signupAndGetCookie(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	otherID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "bob@example.com"))
	execRouteTestSQL(t, "UPDATE users SET display_name = 'Alice' WHERE id = $1", userID)
	execRouteTestSQL(t,
		"INSERT INTO user_identities (user_id, provider, subject) VALUES ($1, 'mock', 'bob')", otherID)

	rec := getAccountRoute(t, router, cookie)

	assertJSONBody(t, rec, fmt.Sprintf(
		`{
			"id": %q, "email": %q, "displayName": "Alice", "hasPassword": true, "identities": [],
			"twoFactor": {"enabled": false}, "sessionIssuedVia": "password"
		}`,
		userID, testAliceEmail))
}

func TestRoute_GetAccount_passwordlessReauthenticatedAccount_returnsIdentitiesAndReauthenticatedUntil(t *testing.T) {
	setupRouteTest(t)
	router := buildAccountTestRouter()
	cookie := signupAndGetCookie(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	reauthenticatedAt := time.Now().UTC().Truncate(time.Second)
	execRouteTestSQL(t, "UPDATE users SET display_name = 'Alice', password_hash = NULL WHERE id = $1", userID)
	execRouteTestSQL(t, `INSERT INTO user_identities (user_id, provider, subject, created_at) VALUES
		($1, 'second', 'alice', '2026-12-02T09:00:00Z'), ($1, 'first', 'alice', '2026-12-01T18:00:00+09:00')`, userID)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = $2 WHERE user_id = $1", userID, reauthenticatedAt)

	rec := getAccountRoute(t, router, cookie)

	assertJSONBody(t, rec, fmt.Sprintf(`{
		"id": %q, "email": %q, "displayName": "Alice", "hasPassword": false,
		"identities": [
			{"provider": "first", "linkedAt": "2026-12-01T09:00:00Z"},
			{"provider": "second", "linkedAt": "2026-12-02T09:00:00Z"}
		],
		"reauthenticatedUntil": %q,
		"twoFactor": {"enabled": false}, "sessionIssuedVia": "password"
	}`, userID, testAliceEmail, reauthenticatedAt.Add(session.ReauthenticationWindow).Format(time.RFC3339)))
}

func TestRoute_GetAccount_expiredReauthentication_omitsReauthenticatedUntil(t *testing.T) {
	setupRouteTest(t)
	router := buildAccountTestRouter()
	cookie := signupAndGetCookie(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	execRouteTestSQL(t, "UPDATE users SET display_name = 'Alice' WHERE id = $1", userID)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = $2 WHERE user_id = $1",
		userID, time.Now().Add(-session.ReauthenticationWindow))

	rec := getAccountRoute(t, router, cookie)

	assertJSONBody(t, rec, fmt.Sprintf(
		`{
			"id": %q, "email": %q, "displayName": "Alice", "hasPassword": true, "identities": [],
			"twoFactor": {"enabled": false}, "sessionIssuedVia": "password"
		}`,
		userID, testAliceEmail))
}

func TestRoute_GetAccount_twoFactorEnabled_returnsEnabledAtAndOwnRecoveryCodeCount(t *testing.T) {
	setupRouteTest(t)
	router := buildAccountTestRouter()
	cookie := signupAndGetCookie(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	otherID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "bob@example.com"))
	execRouteTestSQL(t, "UPDATE users SET display_name = 'Alice' WHERE id = $1", userID)
	execRouteTestSQL(t, `INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, enabled_at)
		VALUES ($1, '\x00', 1, '2026-12-01T18:00:00+09:00')`, userID)
	execRouteTestSQL(t, `INSERT INTO user_recovery_codes (user_id, code_hash, key_version) VALUES
		($1, 'hash-1', 1), ($1, 'hash-2', 1), ($2, 'hash-3', 1)`, userID, otherID)
	// Two identities make the account query return two rows, which must not
	// double the recovery code count.
	execRouteTestSQL(t, `INSERT INTO user_identities (user_id, provider, subject, created_at) VALUES
		($1, 'first', 'alice', '2026-12-01T09:00:00Z'), ($1, 'second', 'alice', '2026-12-02T09:00:00Z')`, userID)

	rec := getAccountRoute(t, router, cookie)

	assertJSONBody(t, rec, fmt.Sprintf(`{
		"id": %q, "email": %q, "displayName": "Alice", "hasPassword": true,
		"identities": [
			{"provider": "first", "linkedAt": "2026-12-01T09:00:00Z"},
			{"provider": "second", "linkedAt": "2026-12-02T09:00:00Z"}
		],
		"twoFactor": {"enabled": true, "enabledAt": "2026-12-01T09:00:00Z", "recoveryCodeRemaining": 2},
		"sessionIssuedVia": "password"
	}`, userID, testAliceEmail))
}

func TestRoute_GetAccount_sessionIssuedBySSO_returnsSSO(t *testing.T) {
	setupRouteTest(t)
	router := buildAccountTestRouter()
	cookie := signupAndGetCookie(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	execRouteTestSQL(t, "UPDATE users SET display_name = 'Alice' WHERE id = $1", userID)
	execRouteTestSQL(t, "UPDATE sessions SET issued_via = 'sso' WHERE user_id = $1", userID)

	rec := getAccountRoute(t, router, cookie)

	assertJSONBody(t, rec, fmt.Sprintf(`{
		"id": %q, "email": %q, "displayName": "Alice", "hasPassword": true, "identities": [],
		"twoFactor": {"enabled": false}, "sessionIssuedVia": "sso"
	}`, userID, testAliceEmail))
}
