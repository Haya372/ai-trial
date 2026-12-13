//go:build integration

package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

const withdrawPath = "/auth/me"

type withdrawRouteResult struct {
	code    int
	body    string
	cookies []*http.Cookie
}

func deleteWithdrawRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie) withdrawRouteResult {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodDelete, withdrawPath, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return withdrawRouteResult{
		code: rec.Code, body: strings.TrimSpace(rec.Body.String()), cookies: rec.Result().Cookies(),
	}
}

func userIDByEmail(t *testing.T, email string) string {
	t.Helper()
	var id string
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT id::text FROM users WHERE email = $1", email).Scan(&id); err != nil {
		t.Fatalf("query user %s: %v", email, err)
	}
	return id
}

// ownedRows names, for each kind of data an account owns (SPEC-014), the
// query that counts the rows owned by the user $1.
var ownedRows = []struct{ name, sql string }{
	{"users", "SELECT COUNT(*) FROM users WHERE id = $1"},
	{"sessions", "SELECT COUNT(*) FROM sessions WHERE user_id = $1"},
	{"events", "SELECT COUNT(*) FROM events WHERE user_id = $1"},
	{"recurring_event_series", "SELECT COUNT(*) FROM recurring_event_series WHERE user_id = $1"},
	{"recurring_series_exceptions", `SELECT COUNT(*) FROM recurring_series_exceptions e
		JOIN recurring_event_series s ON s.id = e.series_id WHERE s.user_id = $1`},
	{"tags", "SELECT COUNT(*) FROM tags WHERE user_id = $1"},
	{"event_tags", "SELECT COUNT(*) FROM event_tags et JOIN tags t ON t.id = et.tag_id WHERE t.user_id = $1"},
	{"event_shares", "SELECT COUNT(*) FROM event_shares s JOIN events e ON e.id = s.event_id WHERE e.user_id = $1"},
	{"event_subscriptions", "SELECT COUNT(*) FROM event_subscriptions WHERE user_id = $1"},
	{"user_identities", "SELECT COUNT(*) FROM user_identities WHERE user_id = $1"},
	{"password_reset_tokens", "SELECT COUNT(*) FROM password_reset_tokens WHERE user_id = $1"},
	{"email_change_requests", "SELECT COUNT(*) FROM email_change_requests WHERE user_id = $1"},
	{"sso_link_requests", "SELECT COUNT(*) FROM sso_link_requests WHERE user_id = $1"},
	{"email_notifications", "SELECT COUNT(*) FROM email_notifications WHERE user_id = $1"},
	{"sso_authorizations", "SELECT COUNT(*) FROM sso_authorizations WHERE user_id = $1"},
}

// childTables hold rows reached only through events, series and tags, so
// ownedRows cannot find them once their parents are deleted.
var childTables = []struct{ name, sql string }{
	{"recurring_series_exceptions", "SELECT COUNT(*) FROM recurring_series_exceptions"},
	{"event_tags", "SELECT COUNT(*) FROM event_tags"},
	{"event_shares", "SELECT COUNT(*) FROM event_shares"},
}

func countRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

// seedOwnedData stores one row of every kind of data the account owns
// (SPEC-014) except event_subscriptions, which need another user's event. It
// returns the user's ID, then the ID of the user's event, which has a share
// link, for another user to subscribe to.
func seedOwnedData(t *testing.T, email string) (string, string) {
	t.Helper()
	userID := userIDByEmail(t, email)
	var seriesID, tagID, eventID string
	if err := routeTestPool.QueryRow(context.Background(), `
		INSERT INTO recurring_event_series (user_id, pattern_type, end_type, end_count, timezone)
		VALUES ($1, 'daily', 'count', 3, 'UTC') RETURNING id::text`, userID).Scan(&seriesID); err != nil {
		t.Fatalf("insert series: %v", err)
	}
	execRouteTestSQL(t, `INSERT INTO recurring_series_exceptions (series_id, excluded_date)
		VALUES ($1, '2026-01-02')`, seriesID)
	if err := routeTestPool.QueryRow(context.Background(), `
		INSERT INTO events (user_id, title, start_at, end_at, series_id)
		VALUES ($1, 'Owned', NOW(), NOW() + INTERVAL '1 hour', $2) RETURNING id::text`,
		userID, seriesID).Scan(&eventID); err != nil {
		t.Fatalf("insert event: %v", err)
	}
	if err := routeTestPool.QueryRow(context.Background(), `
		INSERT INTO tags (user_id, name, color) VALUES ($1, 'Work', 'indigo') RETURNING id::text`,
		userID).Scan(&tagID); err != nil {
		t.Fatalf("insert tag: %v", err)
	}
	execRouteTestSQL(t, "INSERT INTO event_tags (event_id, tag_id, position) VALUES ($1, $2, 0)", eventID, tagID)
	execRouteTestSQL(t, `INSERT INTO event_shares (event_id, token_hash, expires_at)
		VALUES ($1, gen_random_uuid()::text, NOW() + INTERVAL '1 day')`, eventID)
	execRouteTestSQL(t, `INSERT INTO user_identities (user_id, provider, subject)
		VALUES ($1, 'mock', $1::text)`, userID)
	execRouteTestSQL(t, `INSERT INTO password_reset_tokens (user_id, token_hash, expires_at)
		VALUES ($1, gen_random_uuid()::text, NOW() + INTERVAL '1 hour')`, userID)
	insertRouteTestEmailChangeRequest(t, email)
	execRouteTestSQL(t, `INSERT INTO sso_link_requests (token_hash, user_id, provider, subject, email, expires_at)
		VALUES (gen_random_uuid()::text, $1, 'mock', 'link-' || $1::text, $2, NOW() + INTERVAL '10 minutes')`,
		userID, email)
	execRouteTestSQL(t, `INSERT INTO email_notifications (user_id, recipient_email, kind, status, sent_at)
		VALUES ($1, $2, 'account_locked', 'sent', NOW())`, userID, email)
	execRouteTestSQL(t, `INSERT INTO sso_authorizations
		(state_hash, provider, code_verifier, nonce, expires_at, purpose, user_id)
		VALUES (gen_random_uuid()::text, 'mock', 'verifier', 'nonce', NOW() + INTERVAL '10 minutes', 'reauth', $1)`,
		userID)
	return userID, eventID
}

func subscribe(t *testing.T, userID, eventID string) {
	t.Helper()
	execRouteTestSQL(t, "INSERT INTO event_subscriptions (event_id, user_id) VALUES ($1, $2)", eventID, userID)
}

// subscribeToAnotherUsersEvent completes the data seedOwnedData leaves out, so
// that every kind of data the account owns can be checked to be kept.
func subscribeToAnotherUsersEvent(t *testing.T, router *chi.Mux, userID string) {
	t.Helper()
	const sharerEmail = "withdraw-sharer@ex.com"
	signupAndGetCookie(t, router, sharerEmail)
	start := time.Now()
	subscribe(t, userID, insertRouteTestEvent(t, userIDByEmail(t, sharerEmail), "Shared", start, start.Add(time.Hour)))
}

func assertExpiredSessionCookie(t *testing.T, cookies []*http.Cookie) {
	t.Helper()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v, want one", cookies)
	}
	c := cookies[0]
	if c.Name != testSessionCookieName || c.Value != "" || c.MaxAge >= 0 || c.Path != "/" ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v, want an expired HttpOnly Secure SameSite=Strict session_id on /", c)
	}
}

func TestRoute_WithdrawAccount_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	if got := deleteWithdrawRoute(t, buildRouteTestRouter(), nil); got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

func TestRoute_WithdrawAccount_reauthenticated_deletesEverythingTheAccountOwns(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "withdraw@ex.com", "withdraw-other@ex.com"
	current := signupAndGetCookie(t, router, email)
	otherDevice := loginAndGetCookie(t, router, email)
	otherUser := signupAndGetCookie(t, router, otherEmail)
	userID, eventID := seedOwnedData(t, email)
	otherID, otherEventID := seedOwnedData(t, otherEmail)
	// Subscribing both ways checks the withdrawn user's own subscription
	// (through user_id) and the other user's one to the withdrawn user's event
	// (through event_id) are both deleted.
	subscribe(t, otherID, eventID)
	subscribe(t, userID, otherEventID)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'")

	got := deleteWithdrawRoute(t, router, current)

	if got.code != http.StatusNoContent || got.body != "" {
		t.Fatalf("response = %+v, want 204 without a body", got)
	}
	assertExpiredSessionCookie(t, got.cookies)
	for _, rows := range ownedRows {
		if n := countRows(t, rows.sql, userID); n != 0 {
			t.Errorf("withdrawn user's %s = %d, want 0", rows.name, n)
		}
	}
	for _, rows := range childTables {
		if n := countRows(t, rows.sql); n != 1 {
			t.Errorf("%s = %d, want only the other user's 1", rows.name, n)
		}
	}
	assertSessionNotExistsInDB(t, otherDevice.Value)
	// The other user's subscription to the withdrawn user's event is deleted
	// with the event (SPEC-004); everything else the other user owns is kept.
	if n := countRows(t, "SELECT COUNT(*) FROM event_subscriptions WHERE event_id = $1", eventID); n != 0 {
		t.Errorf("subscriptions to the withdrawn user's event = %d, want 0", n)
	}
	for _, rows := range ownedRows {
		want := 1
		if rows.name == "event_subscriptions" {
			want = 0
		}
		if n := countRows(t, rows.sql, otherID); n != want {
			t.Errorf("other user's %s = %d, want %d", rows.name, n, want)
		}
	}
	assertSessionExistsInDB(t, otherUser.Value)
}

func TestRoute_WithdrawAccount_sameEmailCanSignUpAgain(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "withdraw-again@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW()")

	if got := deleteWithdrawRoute(t, router, cookie); got.code != http.StatusNoContent {
		t.Fatalf("withdraw = %+v, want 204", got)
	}

	if res := postLogin(t, router, email, testPassword); res.code != http.StatusUnauthorized {
		t.Errorf("login after withdrawal = %d %s, want 401", res.code, res.body)
	}
	signupAndGetCookie(t, router, email)
}

func TestRoute_WithdrawAccount_notReauthenticated_returns403AndKeepsAccount(t *testing.T) {
	tests := []struct {
		name string
		sql  string
	}{
		{caseNeverReauthed, sqlClearReauthentication},
		{caseReauthExpired, sqlExpireReauthentication},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			const email = "withdraw-expired@ex.com"
			cookie := signupAndGetCookie(t, router, email)
			userID, _ := seedOwnedData(t, email)
			subscribeToAnotherUsersEvent(t, router, userID)
			execRouteTestSQL(t, tt.sql)

			got := deleteWithdrawRoute(t, router, cookie)

			if got.code != http.StatusForbidden || got.body != reauthRequiredBody {
				t.Errorf("response = %+v, want 403 %s", got, reauthRequiredBody)
			}
			if len(got.cookies) != 0 {
				t.Errorf("cookies = %+v, want none", got.cookies)
			}
			for _, rows := range ownedRows {
				if n := countRows(t, rows.sql, userID); n == 0 {
					t.Errorf("%s = 0, want kept", rows.name)
				}
			}
		})
	}
}

// A trigger fails the cascade partway, so the test checks that the deletes
// that already ran are rolled back with it (SPEC-014).
func TestRoute_WithdrawAccount_deleteFails_returns500AndKeepsAccount(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email = "withdraw-fails@ex.com"
	cookie := signupAndGetCookie(t, router, email)
	userID, _ := seedOwnedData(t, email)
	subscribeToAnotherUsersEvent(t, router, userID)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW()")
	execRouteTestSQL(t, `CREATE FUNCTION withdraw_test_fail() RETURNS TRIGGER AS $$
		BEGIN RAISE EXCEPTION 'withdraw test failure'; END; $$ LANGUAGE plpgsql`)
	t.Cleanup(func() {
		if _, err := routeTestPool.Exec(context.Background(),
			"DROP FUNCTION IF EXISTS withdraw_test_fail() CASCADE"); err != nil {
			t.Errorf("drop trigger function: %v", err)
		}
	})
	execRouteTestSQL(t, `CREATE TRIGGER withdraw_test_fail BEFORE DELETE ON email_notifications
		FOR EACH ROW EXECUTE FUNCTION withdraw_test_fail()`)

	got := deleteWithdrawRoute(t, router, cookie)

	if got.code != http.StatusInternalServerError {
		t.Fatalf("response = %+v, want 500", got)
	}
	if len(got.cookies) != 0 {
		t.Errorf("cookies = %+v, want none", got.cookies)
	}
	for _, rows := range ownedRows {
		if n := countRows(t, rows.sql, userID); n == 0 {
			t.Errorf("%s = 0, want kept", rows.name)
		}
	}
}
