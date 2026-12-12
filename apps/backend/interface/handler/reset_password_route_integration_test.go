//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const resetNewPassword = "NewSecure2@"

type resetResult struct {
	code   int
	body   string
	cookie string
}

func postReset(t *testing.T, router *chi.Mux, token, password string) resetResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, postJSON(t, "/auth/password-reset", map[string]string{
		"token": token, fieldPassword: password,
	}))
	return resetResult{code: rec.Code, body: rec.Body.String(), cookie: rec.Header().Get("Set-Cookie")}
}

// requestResetToken signs up email, requests a reset and returns the
// plaintext token from the queued email.
func requestResetToken(t *testing.T, router *chi.Mux, email string) string {
	t.Helper()
	if res := postResetRequest(t, router, email); res.code != http.StatusAccepted {
		t.Fatalf("reset request: %d %s", res.code, res.body)
	}
	urls := resetEmailURLs(t, email)
	if len(urls) == 0 {
		t.Fatal("no password_reset email queued")
	}
	plain, ok := strings.CutPrefix(urls[len(urls)-1], routeTestResetURLPrefix)
	if !ok || plain == "" {
		t.Fatalf("resetUrl = %q, want a token after %q", urls[len(urls)-1], routeTestResetURLPrefix)
	}
	return plain
}

func goneMessage(t *testing.T, res resetResult) string {
	t.Helper()
	if res.code != http.StatusGone {
		t.Fatalf("expected 410, got %d: %s", res.code, res.body)
	}
	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(res.body), &body); err != nil {
		t.Fatalf("decode body %q: %v", res.body, err)
	}
	if body.Code != codeGone {
		t.Errorf("code = %q, want GONE", body.Code)
	}
	return body.Message
}

func TestRoute_ResetPassword_validToken_resetsPasswordUnlocksAndRevokesSessions(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "do-reset@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	signupAndGetCookie(t, router, "reset-bystander@ex.com")
	for range 5 {
		postLogin(t, router, email, "WrongPass1!")
	}
	if s := userLockState(t, email); s.lockedUntil == nil {
		t.Fatal("precondition: the account must be locked")
	}
	token := requestResetToken(t, router, email)
	insertRouteTestEmailChangeRequest(t, email)
	insertRouteTestEmailChangeRequest(t, "reset-bystander@ex.com")

	res := postReset(t, router, token, resetNewPassword)

	if res.code != http.StatusNoContent || res.body != "" || res.cookie != "" {
		t.Fatalf("response = %d %q cookie %q, want 204 with no body or cookie", res.code, res.body, res.cookie)
	}
	if s := userLockState(t, email); s.failedCount != 0 || s.lockedUntil != nil {
		t.Errorf("lock state = %+v, want failed count 0 and no lock", s)
	}
	assertSessionNotExistsInDB(t, cookie.Value)
	if n := sessionCountFor(t, email); n != 0 {
		t.Errorf("sessions = %d, want 0", n)
	}
	if hashes := storedResetTokenHashes(t, email); len(hashes) != 0 {
		t.Errorf("reset tokens = %d, want 0: the used token must be deleted", len(hashes))
	}
	if n := emailChangeRequestCount(t, email); n != 0 {
		t.Errorf("email change requests = %d, want 0: the unused link must be invalidated", n)
	}
	if n := emailChangeRequestCount(t, "reset-bystander@ex.com"); n != 1 {
		t.Errorf("other user's email change requests = %d, want 1 unchanged", n)
	}
	if got := postLogin(t, router, email, testPassword); got.code != http.StatusUnauthorized {
		t.Errorf("login with the old password = %d, want 401", got.code)
	}
	if got := postLogin(t, router, email, resetNewPassword); got.code != http.StatusOK {
		t.Errorf("login with the new password = %d %s, want 200", got.code, got.body)
	}
}

func TestRoute_ResetPassword_samePassword_isAccepted(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "same-pw@ex.com"
	signupAndGetCookie(t, router, email)
	token := requestResetToken(t, router, email)

	if res := postReset(t, router, token, testPassword); res.code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", res.code, res.body)
	}
	if got := postLogin(t, router, email, testPassword); got.code != http.StatusOK {
		t.Errorf("login = %d, want 200", got.code)
	}
}

func TestRoute_ResetPassword_invalidPassword_returns400AndKeepsToken(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "bad-pw@ex.com"
	signupAndGetCookie(t, router, email)
	token := requestResetToken(t, router, email)

	res := postReset(t, router, token, "short")

	if res.code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", res.code, res.body)
	}
	var body struct {
		Details []struct {
			Field string `json:"field"`
			Code  string `json:"code"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(res.body), &body); err != nil {
		t.Fatalf("decode body %q: %v", res.body, err)
	}
	if len(body.Details) != 1 || body.Details[0].Field != fieldPassword ||
		body.Details[0].Code != user.CodePasswordTooShort {
		t.Errorf("details = %+v, want one password %s", body.Details, user.CodePasswordTooShort)
	}
	if got := postReset(t, router, token, resetNewPassword); got.code != http.StatusNoContent {
		t.Errorf("reset with the same token afterwards = %d %s, want 204", got.code, got.body)
	}
}

func TestRoute_ResetPassword_unknownUsedOrExpiredToken_returns410WithSameMessage(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "gone@ex.com"
	signupAndGetCookie(t, router, email)

	unknown := goneMessage(t, postReset(t, router, "unknown-token", resetNewPassword))

	used := requestResetToken(t, router, email)
	if res := postReset(t, router, used, resetNewPassword); res.code != http.StatusNoContent {
		t.Fatalf("first reset: %d %s", res.code, res.body)
	}
	reused := goneMessage(t, postReset(t, router, used, resetNewPassword))

	replaced := requestResetToken(t, router, email)
	requestResetToken(t, router, email)
	superseded := goneMessage(t, postReset(t, router, replaced, resetNewPassword))

	expired := requestResetToken(t, router, email)
	if _, err := routeTestPool.Exec(context.Background(), `
		UPDATE password_reset_tokens SET created_at = NOW() - INTERVAL '31 minutes',
		expires_at = NOW() - INTERVAL '1 minute'`); err != nil {
		t.Fatalf("expire token: %v", err)
	}
	expiredMsg := goneMessage(t, postReset(t, router, expired, resetNewPassword))

	for name, msg := range map[string]string{"used": reused, "superseded": superseded, "expired": expiredMsg} {
		if msg != unknown {
			t.Errorf("%s token message = %q, want the same as unknown %q", name, msg, unknown)
		}
	}
}

func TestRoute_ResetPassword_concurrentSameToken_onlyOneSucceeds(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "race-reset@ex.com"
	signupAndGetCookie(t, router, email)
	token := requestResetToken(t, router, email)

	const n = 5
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			codes <- postReset(t, router, token, resetNewPassword).code
		})
	}
	wg.Wait()
	close(codes)

	counts := map[int]int{}
	for c := range codes {
		counts[c]++
	}
	if counts[http.StatusNoContent] != 1 || counts[http.StatusGone] != n-1 {
		t.Errorf("status counts = %v, want one 204 and %d 410", counts, n-1)
	}
}
