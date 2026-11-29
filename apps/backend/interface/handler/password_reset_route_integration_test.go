//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
