//go:build integration

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Haya372/ai-trial/backend/domain/emailchangerequest"
)

const wantEmailChangeURLPrefix = routeTestWebAppOrigin + "/email-change#token="

type emailChangeRouteResult struct {
	code       int
	body       string
	retryAfter string
}

func postEmailChangeRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie, newEmail string) emailChangeRouteResult {
	t.Helper()
	req := postJSON(t, emailChangeRequestsPath, map[string]string{"newEmail": newEmail})
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return emailChangeRouteResult{
		code: rec.Code, body: strings.TrimSpace(rec.Body.String()), retryAfter: rec.Header().Get("Retry-After"),
	}
}

// signupReauthenticated signs up a user whose session was reauthenticated a
// minute ago.
func signupReauthenticated(t *testing.T, router *chi.Mux, email string) *http.Cookie {
	t.Helper()
	cookie := signupAndGetCookie(t, router, email)
	execRouteTestSQL(t, `UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'
		WHERE user_id = (SELECT id FROM users WHERE email = $1)`, email)
	return cookie
}

type storedEmailChange struct {
	tokenHash string
	newEmail  string
}

func storedEmailChanges(t *testing.T, email string) []storedEmailChange {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), `
		SELECT r.token_hash, r.new_email FROM email_change_requests r JOIN users u ON u.id = r.user_id
		WHERE u.email = $1 AND r.expires_at = r.created_at + INTERVAL '24 hours'`, email)
	if err != nil {
		t.Fatalf("query email change requests: %v", err)
	}
	defer rows.Close()
	var out []storedEmailChange
	for rows.Next() {
		var c storedEmailChange
		if err := rows.Scan(&c.tokenHash, &c.newEmail); err != nil {
			t.Fatalf("scan email change request: %v", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read email change requests: %v", err)
	}
	return out
}

type confirmationEmail struct {
	recipient string
	url       string
}

func confirmationEmails(t *testing.T, email string) []confirmationEmail {
	t.Helper()
	rows, err := routeTestPool.Query(context.Background(), `
		SELECT n.recipient_email, n.template_params->>'confirmationUrl'
		FROM email_notifications n JOIN users u ON u.id = n.user_id
		WHERE u.email = $1 AND n.kind = 'email_change_confirmation' AND n.status = 'pending'
		ORDER BY n.requested_at, n.id`, email)
	if err != nil {
		t.Fatalf("query confirmation emails: %v", err)
	}
	defer rows.Close()
	var out []confirmationEmail
	for rows.Next() {
		var c confirmationEmail
		if err := rows.Scan(&c.recipient, &c.url); err != nil {
			t.Fatalf("scan confirmation email: %v", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read confirmation emails: %v", err)
	}
	return out
}

func TestRoute_RequestEmailChange_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	got := postEmailChangeRoute(t, buildRouteTestRouter(), nil, emailChangeNewEmail)

	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_RequestEmailChange_freeAddress_replacesLinkAndQueuesConfirmation(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "change@ex.com", "change-other@ex.com"
	cookie := signupReauthenticated(t, router, email)
	signupAndGetCookie(t, router, otherEmail)
	insertRouteTestEmailChangeRequest(t, email)
	insertRouteTestEmailChangeRequest(t, otherEmail)
	old := storedEmailChanges(t, email)

	got := postEmailChangeRoute(t, router, cookie, "  "+emailChangeNewEmail+" ")

	if got.code != http.StatusAccepted || got.body != "" {
		t.Fatalf("response = %+v, want 202 without a body", got)
	}
	stored := storedEmailChanges(t, email)
	if len(stored) != 1 || stored[0].newEmail != emailChangeNewEmail || stored[0].tokenHash == old[0].tokenHash {
		t.Fatalf("stored = %+v, want only a new link to %s replacing %+v", stored, emailChangeNewEmail, old)
	}
	emails := confirmationEmails(t, email)
	if len(emails) != 1 || emails[0].recipient != emailChangeNewEmail ||
		!strings.HasPrefix(emails[0].url, wantEmailChangeURLPrefix) {
		t.Fatalf("confirmation emails = %+v, want one to %s with a link under %s",
			emails, emailChangeNewEmail, wantEmailChangeURLPrefix)
	}
	token := emailchangerequest.NewToken(strings.TrimPrefix(emails[0].url, wantEmailChangeURLPrefix))
	if token.Hash().String() != stored[0].tokenHash {
		t.Error("the token in confirmationUrl does not hash to the stored token hash")
	}
	if n := emailChangeRequestCount(t, otherEmail); n != 1 {
		t.Errorf("other user's email change requests = %d, want 1 unchanged", n)
	}
	if got := confirmationEmails(t, otherEmail); len(got) != 0 {
		t.Errorf("other user's confirmation emails = %+v, want none", got)
	}
}

// The response for an address another account uses matches a free one, so
// it does not reveal registration; nothing is issued or sent (SPEC-014).
func TestRoute_RequestEmailChange_takenByAnotherAccount_returns202WithoutIssuing(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, takenEmail = "change-taken@ex.com", "taken@ex.com"
	cookie := signupReauthenticated(t, router, email)
	signupAndGetCookie(t, router, takenEmail)
	insertRouteTestEmailChangeRequest(t, email)
	old := storedEmailChanges(t, email)

	got := postEmailChangeRoute(t, router, cookie, "TAKEN@ex.com")

	if got.code != http.StatusAccepted || got.body != "" {
		t.Fatalf("response = %+v, want 202 without a body", got)
	}
	if stored := storedEmailChanges(t, email); len(stored) != 1 || stored[0] != old[0] {
		t.Errorf("stored = %+v, want %+v unchanged", stored, old)
	}
	if got := confirmationEmails(t, email); len(got) != 0 {
		t.Errorf("confirmation emails = %+v, want none", got)
	}
}

func TestRoute_RequestEmailChange_notReauthenticated_returns403(t *testing.T) {
	tests := []struct {
		name string
		sql  string
	}{
		{"never reauthenticated", "UPDATE sessions SET reauthenticated_at = NULL"},
		{caseReauthExpired, "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '10 minutes'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			const email = "change-expired@ex.com"
			cookie := signupAndGetCookie(t, router, email)
			execRouteTestSQL(t, tt.sql)

			got := postEmailChangeRoute(t, router, cookie, emailChangeNewEmail)

			if got.code != http.StatusForbidden || got.body != reauthRequiredBody {
				t.Errorf("response = %+v, want 403 %s", got, reauthRequiredBody)
			}
			if n := emailChangeRequestCount(t, email); n != 0 {
				t.Errorf("email change requests = %d, want 0", n)
			}
		})
	}
}

func TestRoute_RequestEmailChange_invalidAddress_returns400(t *testing.T) {
	const email = "Change-Same@ex.com"
	tests := []struct {
		name     string
		newEmail string
		wantBody string
	}{
		{"unparsable", "not an address", `{"code":"VALIDATION_ERROR","message":"Invalid request body"}`},
		{"invalid format", "user@localhost", `{"code":"VALIDATION_ERROR","message":"Validation failed","details":[` +
			`{"field":"newEmail","code":"INVALID_FORMAT","message":"Invalid email format"}]}`},
		{"same as current ignoring case", "change-same@EX.com", `{"code":"VALIDATION_ERROR",` +
			`"message":"Validation failed","details":[` +
			`{"field":"newEmail","code":"SAME_AS_CURRENT","message":"New email is the same as the current one"}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			cookie := signupReauthenticated(t, router, email)

			got := postEmailChangeRoute(t, router, cookie, tt.newEmail)

			if got.code != http.StatusBadRequest || got.body != tt.wantBody {
				t.Errorf("response = %+v, want 400 %s", got, tt.wantBody)
			}
			if n := emailChangeRequestCount(t, email); n != 0 {
				t.Errorf("email change requests = %d, want 0", n)
			}
		})
	}
}

// Requests to a taken address count too, so the limit cannot be used to
// tell registered addresses apart; rejected input does not count (SPEC-014).
func TestRoute_RequestEmailChange_sixthRequestInAnHour_returns429(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, takenEmail = "change-limit@ex.com", "limit-taken@ex.com"
	cookie := signupReauthenticated(t, router, email)
	signupAndGetCookie(t, router, takenEmail)

	if got := postEmailChangeRoute(t, router, cookie, email); got.code != http.StatusBadRequest {
		t.Fatalf("same-as-current request = %+v, want 400", got)
	}
	for i, addr := range []string{"a@ex.com", takenEmail, "b@ex.com", takenEmail, "c@ex.com"} {
		if got := postEmailChangeRoute(t, router, cookie, addr); got.code != http.StatusAccepted {
			t.Fatalf("request %d = %+v, want 202", i+1, got)
		}
	}
	before := storedEmailChanges(t, email)

	got := postEmailChangeRoute(t, router, cookie, "d@ex.com")

	want := `{"code":"TOO_MANY_REQUESTS","message":"Too many requests"}`
	if got.code != http.StatusTooManyRequests || got.body != want {
		t.Fatalf("response = %+v, want 429 %s", got, want)
	}
	if got.retryAfter == "" || got.retryAfter == "0" {
		t.Errorf("Retry-After = %q, want positive seconds", got.retryAfter)
	}
	if after := storedEmailChanges(t, email); len(after) != 1 || after[0] != before[0] {
		t.Errorf("stored = %+v, want %+v unchanged", after, before)
	}
	if n := len(confirmationEmails(t, email)); n != 3 {
		t.Errorf("confirmation emails = %d, want 3", n)
	}
}
