//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// completeSSOLinkRouteRequest builds a POST to /auth/sso/links/current with
// an optional sso_link cookie and a JSON body containing the password.
func completeSSOLinkRouteRequest(
	t *testing.T, token string, withCookie bool, password string,
) *http.Request {
	t.Helper()
	body := map[string]string{fieldPassword: password}
	req := postJSON(t, ssoLinkPath, body)
	if withCookie {
		//nolint:gosec // test cookie; Secure/HttpOnly are irrelevant here
		req.AddCookie(&http.Cookie{Name: ssoLinkCookieName, Value: token})
	}
	return req
}

func TestRoute_CompleteSSOLink_success_returns200WithSessionAndDeletesLinkRequest(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "complete-ok@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "complete-ok@ex.com", time.Now())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, token.String(), true, testPassword))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["id"] == nil || body["email"] == nil || body["displayName"] == nil {
		t.Errorf("body missing user fields: %v", body)
	}
	if body["email"] != "complete-ok@ex.com" {
		t.Errorf("email = %q, want complete-ok@ex.com", body["email"])
	}
	// session cookie must be set and stored as hash only (ADR-033)
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("expected session_id cookie")
	}
	assertSessionExistsInDB(t, sessionCookie.Value)
	// sso_link cookie must be expired
	assertSSOLinkCookieCleared(t, rec)
	// link request must be deleted
	if n := linkRequestCount(t, token); n != 0 {
		t.Errorf("link requests remaining = %d, want 0", n)
	}
}

func TestRoute_CompleteSSOLink_wrongPassword_returns401LeavingLinkRequestIntact(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "complete-wrong@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "complete-wrong@ex.com", time.Now())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, token.String(), true, "WrongPass1!"))

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != "UNAUTHORIZED" {
		t.Errorf("code = %q, want UNAUTHORIZED", body.Code)
	}
	// link request must still be there so the user can retry
	if n := linkRequestCount(t, token); n != 1 {
		t.Errorf("link requests = %d, want 1 (retry allowed)", n)
	}
}

func TestRoute_CompleteSSOLink_unknownToken_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, "no-such-token", true, testPassword))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_CompleteSSOLink_noCookie_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, "", false, testPassword))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_CompleteSSOLink_userIsolation_otherUserLinkNotAffected(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	aliceID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "alice-iso@ex.com"))
	bobID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "bob-iso@ex.com"))
	aliceToken := insertRouteTestLinkRequest(t, aliceID, "alice-iso@ex.com", time.Now())
	bobToken := insertRouteTestLinkRequest(t, bobID, "bob-iso@ex.com", time.Now())

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, aliceToken.String(), true, testPassword))

	if rec.Code != http.StatusOK {
		t.Fatalf("alice complete: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	// Alice's link request must be deleted
	if n := linkRequestCount(t, aliceToken); n != 0 {
		t.Errorf("alice link requests = %d, want 0", n)
	}
	// Bob's link request must be untouched
	if n := linkRequestCount(t, bobToken); n != 1 {
		t.Errorf("bob link requests = %d, want 1", n)
	}
}

func TestRoute_CompleteSSOLink_expiredRequest_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "expired-complete@ex.com"))
	issuedAt := time.Now().Add(-1 * 24 * time.Hour) // past expiry
	token := insertRouteTestLinkRequest(t, userID, "expired-complete@ex.com", issuedAt)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, token.String(), true, testPassword))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}

func TestRoute_CompleteSSOLink_identityConflict_returns409WithDetails(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "conflict-complete@ex.com"))
	// First link succeeds
	token1 := insertRouteTestLinkRequest(t, userID, "conflict-complete@ex.com", time.Now())
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, completeSSOLinkRouteRequest(t, token1.String(), true, testPassword))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first link: expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}
	// Insert a second link request with the same provider+subject — same SSO identity
	token2 := insertRouteTestLinkRequest(t, userID, "conflict-complete@ex.com", time.Now())

	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, completeSSOLinkRouteRequest(t, token2.String(), true, testPassword))

	if rec2.Code != http.StatusConflict {
		t.Fatalf("second link: expected 409, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var body struct {
		Code    string `json:"code"`
		Details []struct {
			Code string `json:"code"`
		} `json:"details"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Code != "CONFLICT" {
		t.Errorf("code = %q, want CONFLICT", body.Code)
	}
	if len(body.Details) != 1 || body.Details[0].Code != "SSO_EMAIL_ANOTHER_METHOD" {
		t.Errorf("details = %v, want SSO_EMAIL_ANOTHER_METHOD", body.Details)
	}
}

func TestRoute_CompleteSSOLink_deletedUser_returns410ClearingCookie(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()

	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "deleted-complete@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "deleted-complete@ex.com", time.Now())
	if _, err := routeTestPool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, completeSSOLinkRouteRequest(t, token.String(), true, testPassword))

	assertGoneBody(t, rec)
	assertSSOLinkCookieCleared(t, rec)
}
