//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
)

func TestRoute_GetCurrentSSOLink_validRequest_returns200WithItsEmail(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	alice := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "alice-link@ex.com"))
	bob := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "bob-link@ex.com"))
	token := insertRouteTestLinkRequest(t, alice, "alice-link@ex.com", time.Now())
	insertRouteTestLinkRequest(t, bob, "bob-link@ex.com", time.Now())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 2 || body[fieldEmail] != "alice-link@ex.com" || body["twoFactorEnabled"] != false {
		t.Errorf("body = %v, want only email alice-link@ex.com and twoFactorEnabled false", body)
	}
}

func TestRoute_GetCurrentSSOLink_twoFactorEnabled_returnsTrue(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "alice-link@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "alice-link@ex.com", time.Now())
	execRouteTestSQL(t, `INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, enabled_at)
		VALUES ($1, '\x00', 1, NOW())`, userID)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["twoFactorEnabled"] != true {
		t.Errorf("twoFactorEnabled = %v, want true", body["twoFactorEnabled"])
	}
}

func TestRoute_GetCurrentSSOLink_withoutCookie_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, nil))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_GetCurrentSSOLink_unknownToken_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	token := ssolinkrequest.NewToken("unknown-link-token")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_GetCurrentSSOLink_expiredRequest_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "expired-link@ex.com"))
	issuedAt := time.Now().Add(-ssolinkrequest.ExpiryDuration - time.Second)
	token := insertRouteTestLinkRequest(t, userID, "expired-link@ex.com", issuedAt)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_GetCurrentSSOLink_deletedUser_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "deleted-link@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "deleted-link@ex.com", time.Now())
	if _, err := routeTestPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, ssoLinkRouteRequest(t, http.MethodGet, &token))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}
