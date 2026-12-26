//go:build integration

package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
)

const (
	twoFactorLoginEmail      = "login-second-step@ex.com"
	twoFactorLoginOtherEmail = "login-second-step-other@ex.com"
	fieldRecoveryCode        = "recoveryCode"
)

type twoFactorLoginSetup struct {
	router  *chi.Mux
	userID  string
	enabled enabledTwoFactor
}

// setupTwoFactorLogin signs up a user with two-factor authentication enabled.
func setupTwoFactorLogin(t *testing.T) twoFactorLoginSetup {
	t.Helper()
	setupRouteTest(t)
	router := buildRouteTestRouter()
	userID := getUserIDFromCookie(t, router, signupAndGetCookie(t, router, twoFactorLoginEmail))
	return twoFactorLoginSetup{router: router, userID: userID, enabled: enableRouteTestTwoFactor(t, userID)}
}

// startSecondStep passes the password step and returns its two_factor cookie.
func startSecondStep(t *testing.T, router *chi.Mux, email string) *http.Cookie {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, loginRequest(t, email))
	for _, c := range rec.Result().Cookies() {
		if c.Name == twoFactorCookieName && c.Value != "" {
			return c
		}
	}
	t.Fatalf("login answered %d without a two_factor cookie: %s", rec.Code, rec.Body.String())
	return nil
}

func postSecondStep(
	t *testing.T, router *chi.Mux, cookie *http.Cookie, body map[string]string,
) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, twoFactorLoginPath, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func challengeCount(t *testing.T, cookie *http.Cookie) int {
	t.Helper()
	return countRouteTestRows(t, "SELECT count(*) FROM two_factor_challenges WHERE token_hash = $1",
		securetoken.Hash(cookie.Value))
}

func sessionIssuedVia(t *testing.T, cookieValue string) string {
	t.Helper()
	got := queryStrings(t, "SELECT issued_via FROM sessions WHERE token_hash = $1", securetoken.Hash(cookieValue))
	if len(got) != 1 {
		t.Fatalf("sessions for the cookie = %v, want one", got)
	}
	return got[0]
}

func recoveryCodeCount(t *testing.T, userID string) int {
	t.Helper()
	return countRouteTestRows(t, "SELECT count(*) FROM user_recovery_codes WHERE user_id = $1", userID)
}

func assertChallengeCookieExpired(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == twoFactorCookieName {
			if c.Value != "" || c.MaxAge >= 0 {
				t.Errorf("two_factor cookie = %s, want it expired", c.String())
			}
			return
		}
	}
	t.Error("no two_factor cookie in the response, want it expired")
}

func TestRoute_CompleteTwoFactorLogin_correctCode_issuesPasswordSession(t *testing.T) {
	s := setupTwoFactorLogin(t)
	otherID := getUserIDFromCookie(t, s.router, signupAndGetCookie(t, s.router, twoFactorLoginOtherEmail))
	enableRouteTestTwoFactor(t, otherID)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 3")
	cookie := startSecondStep(t, s.router, twoFactorLoginEmail)
	otherCookie := startSecondStep(t, s.router, twoFactorLoginOtherEmail)

	rec := postSecondStep(t, s.router, cookie, map[string]string{fieldCode: s.enabled.currentCode(t)})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["id"] != s.userID || body["email"] != twoFactorLoginEmail {
		t.Errorf("body = %s, want the signed-in user", rec.Body.String())
	}
	if _, ok := body["recoveryCodeRemaining"]; ok {
		t.Errorf("body = %s, want no recoveryCodeRemaining for an authenticator code", rec.Body.String())
	}
	if via := sessionIssuedVia(t, sessionCookieValue(t, rec)); via != string(session.IssuedViaPassword) {
		t.Errorf("issued_via = %q, want %q", via, session.IssuedViaPassword)
	}
	assertChallengeCookieExpired(t, rec)
	if n := challengeCount(t, cookie); n != 0 {
		t.Errorf("used challenges = %d, want 0", n)
	}
	if step := lastUsedTimeStep(t, twoFactorLoginEmail); step == 0 {
		t.Error("last_used_time_step = 0, want the accepted time step")
	}
	if got := userLockState(t, twoFactorLoginEmail).failedCount; got != 0 {
		t.Errorf("failed_login_count = %d, want 0", got)
	}
	// The other account is left as it was.
	if n := challengeCount(t, otherCookie); n != 1 {
		t.Errorf("other user's challenges = %d, want 1", n)
	}
	if got := userLockState(t, twoFactorLoginOtherEmail).failedCount; got != 3 {
		t.Errorf("other failed_login_count = %d, want 3", got)
	}
}

func TestRoute_CompleteTwoFactorLogin_recoveryCode_consumesItOnce(t *testing.T) {
	s := setupTwoFactorLogin(t)
	code := strings.ToUpper(s.enabled.codes[0].Display())

	rec := postSecondStep(t, s.router, startSecondStep(t, s.router, twoFactorLoginEmail),
		map[string]string{fieldRecoveryCode: code})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		RecoveryCodeRemaining *int `json:"recoveryCodeRemaining"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	want := twofactorcredential.RecoveryCodeCount - 1
	if body.RecoveryCodeRemaining == nil || *body.RecoveryCodeRemaining != want {
		t.Errorf("recoveryCodeRemaining = %v, want %d", body.RecoveryCodeRemaining, want)
	}
	if n := recoveryCodeCount(t, s.userID); n != want {
		t.Errorf("stored recovery codes = %d, want %d", n, want)
	}

	again := postSecondStep(t, s.router, startSecondStep(t, s.router, twoFactorLoginEmail),
		map[string]string{fieldRecoveryCode: code})

	if again.Code != http.StatusUnauthorized {
		t.Fatalf("reusing the recovery code: expected 401, got %d: %s", again.Code, again.Body.String())
	}
}

func TestRoute_CompleteTwoFactorLogin_wrongCode_countsFailureAndKeepsChallenge(t *testing.T) {
	s := setupTwoFactorLogin(t)
	skipIfWrongCodeAccepted(t, s.enabled)
	cookie := startSecondStep(t, s.router, twoFactorLoginEmail)

	rec := postSecondStep(t, s.router, cookie, map[string]string{fieldCode: twoFactorLinkWrongCode})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := userLockState(t, twoFactorLoginEmail).failedCount; got != 1 {
		t.Errorf("failed_login_count = %d, want 1", got)
	}
	if n := challengeCount(t, cookie); n != 1 {
		t.Errorf("challenges = %d, want the challenge kept until it expires", n)
	}
	// Only the session the signup opened.
	if n := sessionCountFor(t, twoFactorLoginEmail); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

func TestRoute_CompleteTwoFactorLogin_fifthFailure_locksAndRejectsTheRightCode(t *testing.T) {
	s := setupTwoFactorLogin(t)
	skipIfWrongCodeAccepted(t, s.enabled)
	cookie := startSecondStep(t, s.router, twoFactorLoginEmail)
	execRouteTestSQL(t, "UPDATE users SET failed_login_count = 4 WHERE email = $1", twoFactorLoginEmail)

	rec := postSecondStep(t, s.router, cookie, map[string]string{fieldCode: twoFactorLinkWrongCode})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	lockedState := userLockState(t, twoFactorLoginEmail)
	if lockedState.lockedUntil == nil {
		t.Fatal("locked_until = NULL, want the account locked")
	}
	if n := len(lockEmails(t, twoFactorLoginEmail)); n != 1 {
		t.Errorf("account_locked emails = %d, want 1", n)
	}

	locked := postSecondStep(t, s.router, cookie, map[string]string{fieldCode: s.enabled.currentCode(t)})

	if locked.Code != http.StatusUnauthorized || locked.Body.String() != rec.Body.String() {
		t.Errorf("right code while locked = %d %s, want the same 401 as a wrong code", locked.Code, locked.Body.String())
	}
	// The lock resets the count to 0, so the attempt while locked must leave
	// both the count and the lock as the locking failure set them.
	if got := userLockState(t, twoFactorLoginEmail); got.failedCount != lockedState.failedCount ||
		got.lockedUntil == nil || !got.lockedUntil.Equal(*lockedState.lockedUntil) {
		t.Errorf("lock state = %+v, want %+v left as the lock set it", got, lockedState)
	}
	if n := sessionCountFor(t, twoFactorLoginEmail); n != 1 {
		t.Errorf("sessions = %d, want 1", n)
	}
}

func TestRoute_CompleteTwoFactorLogin_challengeGone_returns410(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(*testing.T, twoFactorLoginSetup, *http.Cookie) *http.Cookie
		// sessionsLeft is the signup's session, which a withdrawal deletes.
		sessionsLeft int
	}{
		{caseNoCookie, func(*testing.T, twoFactorLoginSetup, *http.Cookie) *http.Cookie { return nil }, 1},
		{"unknown token", func(*testing.T, twoFactorLoginSetup, *http.Cookie) *http.Cookie {
			return &http.Cookie{Name: twoFactorCookieName, Value: "unknown-token"}
		}, 1},
		{"expired", func(t *testing.T, _ twoFactorLoginSetup, c *http.Cookie) *http.Cookie {
			t.Helper()
			execRouteTestSQL(t, "UPDATE two_factor_challenges SET created_at = NOW() - interval '5 minutes',"+
				" expires_at = NOW() WHERE token_hash = $1", securetoken.Hash(c.Value))
			return c
		}, 1},
		{"two-factor authentication disabled", func(t *testing.T, s twoFactorLoginSetup, c *http.Cookie) *http.Cookie {
			t.Helper()
			execRouteTestSQL(t, "DELETE FROM user_totp_credentials WHERE user_id = $1", s.userID)
			return c
		}, 1},
		{caseUserDeleted, func(t *testing.T, s twoFactorLoginSetup, c *http.Cookie) *http.Cookie {
			t.Helper()
			execRouteTestSQL(t, "DELETE FROM users WHERE id = $1", s.userID)
			return c
		}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := setupTwoFactorLogin(t)
			cookie := tt.prepare(t, s, startSecondStep(t, s.router, twoFactorLoginEmail))

			rec := postSecondStep(t, s.router, cookie, map[string]string{fieldCode: s.enabled.currentCode(t)})

			if rec.Code != http.StatusGone {
				t.Fatalf("expected 410, got %d: %s", rec.Code, rec.Body.String())
			}
			assertChallengeCookieExpired(t, rec)
			if n := countRouteTestRows(t, "SELECT count(*) FROM sessions WHERE user_id = $1", s.userID); n != tt.sessionsLeft {
				t.Errorf("sessions = %d, want %d", n, tt.sessionsLeft)
			}
		})
	}
}

func TestRoute_CompleteTwoFactorLogin_bothCodes_returns400(t *testing.T) {
	s := setupTwoFactorLogin(t)

	rec := postSecondStep(t, s.router, startSecondStep(t, s.router, twoFactorLoginEmail), map[string]string{
		fieldCode: s.enabled.currentCode(t), fieldRecoveryCode: s.enabled.codes[0].Display(),
	})

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if n := recoveryCodeCount(t, s.userID); n != twofactorcredential.RecoveryCodeCount {
		t.Errorf("stored recovery codes = %d, want none used", n)
	}
}

// Two devices sending the same code at once: the users row lock lets the
// first one in, and the second sees the code as reused (SPEC-016).
func TestRoute_CompleteTwoFactorLogin_sameCodeConcurrently_acceptsOnlyOne(t *testing.T) {
	s := setupTwoFactorLogin(t)
	cookies := []*http.Cookie{
		startSecondStep(t, s.router, twoFactorLoginEmail),
		startSecondStep(t, s.router, twoFactorLoginEmail),
	}
	code := s.enabled.currentCode(t)

	codes := make([]int, len(cookies))
	var wg sync.WaitGroup
	for i, c := range cookies {
		wg.Go(func() {
			codes[i] = postSecondStep(t, s.router, c, map[string]string{fieldCode: code}).Code
		})
	}
	wg.Wait()

	ok, unauthorized := 0, 0
	for _, c := range codes {
		switch c {
		case http.StatusOK:
			ok++
		case http.StatusUnauthorized:
			unauthorized++
		}
	}
	if ok != 1 || unauthorized != 1 {
		t.Fatalf("status codes = %v, want one 200 and one 401", codes)
	}
	if got := userLockState(t, twoFactorLoginEmail).failedCount; got != 1 {
		t.Errorf("failed_login_count = %d, want 1 for the reused code", got)
	}
}
