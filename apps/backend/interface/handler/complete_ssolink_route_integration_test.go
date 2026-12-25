//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain/ssolinkrequest"
	"github.com/Haya372/ai-trial/backend/domain/totp"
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
	if len(body.Details) != 1 || body.Details[0].Code != codeSSOEmailAnotherMethod {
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

const (
	twoFactorLinkEmail     = "link-2fa@ex.com"
	twoFactorLinkWrongCode = "000000"
)

// skipIfWrongCodeAccepted skips when the random secret happens to accept the
// wrong code, as the steps before and after the current one are accepted too.
func skipIfWrongCodeAccepted(t *testing.T, e enabledTwoFactor) {
	t.Helper()
	now := time.Now()
	for _, d := range []time.Duration{-totp.PeriodSeconds * time.Second, 0, totp.PeriodSeconds * time.Second} {
		code, err := pqtotp.GenerateCodeCustom(e.secret.Base32(), now.Add(d), pqtotp.ValidateOpts{
			Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err != nil {
			t.Fatalf("GenerateCodeCustom: %v", err)
		}
		if code == twoFactorLinkWrongCode {
			t.Skip("the secret accepts the wrong code")
		}
	}
}

// setupTwoFactorLink signs up a user with two-factor authentication enabled
// and a pending link request for them.
func setupTwoFactorLink(t *testing.T, lastUsedStep int64) (*chi.Mux, ssolinkrequest.Token, enabledTwoFactor) {
	t.Helper()
	setupRouteTest(t)
	router := buildRouteTestRouter()
	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, twoFactorLinkEmail))
	enabled := enableRouteTestTwoFactor(t, userID)
	execRouteTestSQL(t, "UPDATE user_totp_credentials SET last_used_time_step = $1 WHERE user_id = $2",
		lastUsedStep, userID)
	return router, insertRouteTestLinkRequest(t, userID, twoFactorLinkEmail, time.Now()), enabled
}

func completeSSOLinkWithCode(
	t *testing.T, router *chi.Mux, token ssolinkrequest.Token, code string,
) *httptest.ResponseRecorder {
	t.Helper()
	body := map[string]string{fieldPassword: testPassword}
	if code != "" {
		body[fieldCode] = code
	}
	req := postJSON(t, ssoLinkPath, body)
	req.AddCookie(&http.Cookie{Name: ssoLinkCookieName, Value: token.String()})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func lastUsedTimeStep(t *testing.T, email string) int64 {
	t.Helper()
	var step int64
	if err := routeTestPool.QueryRow(context.Background(), `
		SELECT c.last_used_time_step FROM user_totp_credentials c JOIN users u ON u.id = c.user_id
		WHERE u.email = $1`, email).Scan(&step); err != nil {
		t.Fatalf("query last_used_time_step: %v", err)
	}
	return step
}

func TestRoute_CompleteSSOLink_twoFactorDisabled_issuesSSOSession(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, "complete-sso@ex.com"))
	token := insertRouteTestLinkRequest(t, userID, "complete-sso@ex.com", time.Now())

	rec := completeSSOLinkWithCode(t, router, token, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	assertSessionIssuedViaSSO(t, sessionCookieValue(t, rec))
}

func TestRoute_CompleteSSOLink_twoFactorEnabled_missingCode_returns400WithoutCounting(t *testing.T) {
	router, token, _ := setupTwoFactorLink(t, 0)

	rec := completeSSOLinkWithCode(t, router, token, "")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"code":"TWO_FACTOR_REQUIRED"`) {
		t.Errorf("body = %s, want details[].code TWO_FACTOR_REQUIRED", rec.Body.String())
	}
	if s := userLockState(t, twoFactorLinkEmail); s.failedCount != 0 {
		t.Errorf("failed_login_count = %d, want 0", s.failedCount)
	}
	if n := linkRequestCount(t, token); n != 1 {
		t.Errorf("link requests = %d, want 1 (kept until it expires)", n)
	}
}

func TestRoute_CompleteSSOLink_twoFactorEnabled_wrongOrReusedCode_returns401AndCounts(t *testing.T) {
	tests := []struct {
		name     string
		lastUsed int64
		code     func(t *testing.T, e enabledTwoFactor) string
	}{
		{name: "wrong", code: func(*testing.T, enabledTwoFactor) string { return twoFactorLinkWrongCode }},
		{
			name:     "reused",
			lastUsed: totp.TimeStepAt(time.Now()) + 1,
			code: func(t *testing.T, e enabledTwoFactor) string {
				t.Helper()
				return e.currentCode(t)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, token, enabled := setupTwoFactorLink(t, tt.lastUsed)
			code := tt.code(t, enabled)
			if tt.name == "wrong" {
				skipIfWrongCodeAccepted(t, enabled)
			}

			rec := completeSSOLinkWithCode(t, router, token, code)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
			}
			if s := userLockState(t, twoFactorLinkEmail); s.failedCount != 1 {
				t.Errorf("failed_login_count = %d, want 1", s.failedCount)
			}
			if n := linkRequestCount(t, token); n != 1 {
				t.Errorf("link requests = %d, want 1", n)
			}
		})
	}
}

func TestRoute_CompleteSSOLink_twoFactorEnabled_fifthWrongCode_locks(t *testing.T) {
	router, token, enabled := setupTwoFactorLink(t, 0)
	skipIfWrongCodeAccepted(t, enabled)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 4 WHERE email = $1", twoFactorLinkEmail)

	rec := completeSSOLinkWithCode(t, router, token, twoFactorLinkWrongCode)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	if s := userLockState(t, twoFactorLinkEmail); s.lockedUntil == nil {
		t.Error("locked_until = NULL, want the account locked")
	}
}

func TestRoute_CompleteSSOLink_twoFactorEnabled_correctCode_linksAndRecordsTimeStep(t *testing.T) {
	router, token, enabled := setupTwoFactorLink(t, 0)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 2 WHERE email = $1", twoFactorLinkEmail)

	rec := completeSSOLinkWithCode(t, router, token, enabled.currentCode(t))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	assertSessionIssuedViaSSO(t, sessionCookieValue(t, rec))
	if step := lastUsedTimeStep(t, twoFactorLinkEmail); step == 0 {
		t.Error("last_used_time_step = 0, want the accepted time step")
	}
	if s := userLockState(t, twoFactorLinkEmail); s.failedCount != 0 {
		t.Errorf("failed_login_count = %d, want 0", s.failedCount)
	}
	if n := linkRequestCount(t, token); n != 0 {
		t.Errorf("link requests = %d, want 0", n)
	}
}
