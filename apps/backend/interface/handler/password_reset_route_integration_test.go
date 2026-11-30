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

	"github.com/Haya372/ai-trial/backend/domain/passwordresettoken"
	"github.com/Haya372/ai-trial/backend/domain/user"
)

const routeTestResetURLPrefix = routeTestWebAppOrigin + "/password-reset#token="

type resetRequestResult struct {
	code int
	body string
}

func postResetRequest(t *testing.T, router *chi.Mux, email string) resetRequestResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, authBody(t, http.MethodPost, "/auth/password-reset/requests", map[string]string{
		fieldEmail: email,
	}))
	return resetRequestResult{code: rec.Code, body: rec.Body.String()}
}

func storedResetTokenHashes(t *testing.T, email string) []string {
	t.Helper()
	return queryStrings(t, `
		SELECT p.token_hash FROM password_reset_tokens p JOIN users u ON u.id = p.user_id
		WHERE u.email = $1`, email)
}

func resetEmailURLs(t *testing.T, email string) []string {
	t.Helper()
	return queryStrings(t, `
		SELECT n.template_params->>'resetUrl'
		FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'password_reset' AND n.status = 'pending'
		ORDER BY n.requested_at, n.id`, email)
}

func queryStrings(t *testing.T, sql string, args ...any) []string {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), sql, args...)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read rows: %v", err)
	}
	return out
}

func tokenHashOfResetURL(t *testing.T, resetURL string) string {
	t.Helper()
	plain, ok := strings.CutPrefix(resetURL, routeTestResetURLPrefix)
	if !ok || plain == "" {
		t.Fatalf("resetUrl = %q, want it to start with %q and carry a token", resetURL, routeTestResetURLPrefix)
	}
	return passwordresettoken.NewToken(plain).Hash().String()
}

func TestRoute_RequestPasswordReset_registeredEmail_issuesTokenAndQueuesEmail(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "reset@ex.com"
	signupAndGetCookie(t, router, email)

	res := postResetRequest(t, router, email)

	if res.code != http.StatusAccepted || res.body != "" {
		t.Fatalf("response = %d %q, want 202 with no body", res.code, res.body)
	}
	hashes := storedResetTokenHashes(t, email)
	urls := resetEmailURLs(t, email)
	if len(hashes) != 1 || len(urls) != 1 {
		t.Fatalf("tokens = %d, password_reset emails = %d, want 1 each", len(hashes), len(urls))
	}
	if tokenHashOfResetURL(t, urls[0]) != hashes[0] {
		t.Error("the token in resetUrl does not hash to the stored token hash")
	}
}

func TestRoute_RequestPasswordReset_again_replacesTokenAndSendsAnotherEmail(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "again@ex.com"
	const other = "other@ex.com"
	signupAndGetCookie(t, router, email)
	signupAndGetCookie(t, router, other)
	postResetRequest(t, router, other)
	otherHashes := storedResetTokenHashes(t, other)

	for range 2 {
		if res := postResetRequest(t, router, email); res.code != http.StatusAccepted {
			t.Fatalf("expected 202, got %d: %s", res.code, res.body)
		}
	}

	urls := resetEmailURLs(t, email)
	if len(urls) != 2 {
		t.Fatalf("password_reset emails = %d, want 2: requests must not be throttled", len(urls))
	}
	hashes := storedResetTokenHashes(t, email)
	if len(hashes) != 1 || hashes[0] != tokenHashOfResetURL(t, urls[1]) {
		t.Errorf("stored token hashes = %v, want only the one from the latest email", hashes)
	}
	if got := storedResetTokenHashes(t, other); len(got) != 1 || got[0] != otherHashes[0] {
		t.Errorf("other user's token hashes = %v, want %v unchanged", got, otherHashes)
	}
}

func TestRoute_RequestPasswordReset_unknownEmail_respondsLikeRegisteredAndDoesNothing(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const registered = "known@ex.com"
	signupAndGetCookie(t, router, registered)

	known := postResetRequest(t, router, registered)
	unknown := postResetRequest(t, router, "unknown@ex.com")

	if unknown != known {
		t.Errorf("unknown email response = %+v, want the same as a registered one %+v", unknown, known)
	}
	var tokens, emails int
	if err := routeTestPool.QueryRow(context.Background(), `
		SELECT (SELECT COUNT(*) FROM password_reset_tokens), (SELECT COUNT(*) FROM email_notifications)`).
		Scan(&tokens, &emails); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if tokens != 1 || emails != 1 {
		t.Errorf("tokens = %d, emails = %d, want 1 each: only the registered email gets them", tokens, emails)
	}
}

func TestRoute_RequestPasswordReset_invalidEmail_returns400(t *testing.T) {
	tests := []struct {
		name       string
		email      string
		wantDetail string
	}{
		{"unparsable by net/mail", "not-an-email", ""},
		{"rejected by user.NewEmail", "a@b", user.CodeInvalidEmailFormat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()

			res := postResetRequest(t, router, tt.email)

			if res.code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", res.code, res.body)
			}
			var body struct {
				Code    string `json:"code"`
				Details []struct {
					Field string `json:"field"`
					Code  string `json:"code"`
				} `json:"details"`
			}
			if err := json.Unmarshal([]byte(res.body), &body); err != nil {
				t.Fatalf("decode body %q: %v", res.body, err)
			}
			if body.Code != codeValidationError {
				t.Errorf("code = %q, want %s", body.Code, codeValidationError)
			}
			switch {
			case tt.wantDetail == "" && len(body.Details) != 0:
				t.Errorf("details = %+v, want none", body.Details)
			case tt.wantDetail != "" &&
				(len(body.Details) != 1 || body.Details[0].Field != fieldEmail || body.Details[0].Code != tt.wantDetail):
				t.Errorf("details = %+v, want one email %s", body.Details, tt.wantDetail)
			}
		})
	}
}

const resetNewPassword = "NewSecure2@"

type resetResult struct {
	code   int
	body   string
	cookie string
}

func postReset(t *testing.T, router *chi.Mux, token, password string) resetResult {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, authBody(t, http.MethodPost, "/auth/password-reset", map[string]string{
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
	for range 5 {
		postLogin(t, router, email, "WrongPass1!")
	}
	if s := userLockState(t, email); s.lockedUntil == nil {
		t.Fatal("precondition: the account must be locked")
	}
	token := requestResetToken(t, router, email)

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
