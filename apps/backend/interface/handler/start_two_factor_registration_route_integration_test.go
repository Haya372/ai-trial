//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/session"
	"github.com/Haya372/ai-trial/backend/domain/totp"
)

type startRegistrationRouteResult struct {
	code       int
	body       string
	secret     string
	otpauthURI string
}

func postStartRegistrationRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie) startRegistrationRouteResult {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, startRegistrationPath, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	res := startRegistrationRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
	if rec.Code == http.StatusOK {
		var body struct {
			Secret     string `json:"secret"`
			OtpauthURI string `json:"otpauthUri"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode body %q: %v", res.body, err)
		}
		res.secret, res.otpauthURI = body.Secret, body.OtpauthURI
	}
	return res
}

type storedRegistration struct {
	sessionID uuid.UUID
	secret    string
	lifetime  time.Duration
}

// storedRegistrations decrypts each of the user's registrations with the
// cipher the route test router uses.
func storedRegistrations(t *testing.T, email string) []storedRegistration {
	t.Helper()
	rows, err := routeTestPool.Query(t.Context(), `SELECT r.user_id, r.session_id, r.encrypted_secret, r.key_version,
			r.expires_at - r.created_at
		FROM totp_registrations r JOIN users u ON u.id = r.user_id WHERE u.email = $1`, email)
	if err != nil {
		t.Fatalf("query registrations: %v", err)
	}
	defer rows.Close()
	var got []storedRegistration
	for rows.Next() {
		var (
			userID  uuid.UUID
			reg     storedRegistration
			enc     []byte
			version int16
		)
		if err := rows.Scan(&userID, &reg.sessionID, &enc, &version, &reg.lifetime); err != nil {
			t.Fatalf("scan registration: %v", err)
		}
		encrypted, err := totp.NewEncryptedSecret(enc)
		if err != nil {
			t.Fatalf("NewEncryptedSecret: %v", err)
		}
		secret, err := routeTestCipher.Decrypt(userID, encrypted, totp.KeyVersion(version))
		if err != nil {
			t.Fatalf("decrypt registration: %v", err)
		}
		reg.secret = secret.Base32()
		got = append(got, reg)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate registrations: %v", err)
	}
	return got
}

func sessionIDOf(t *testing.T, cookie *http.Cookie) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT id FROM sessions WHERE token_hash = $1", session.NewToken(cookie.Value).Hash().String(),
	).Scan(&id); err != nil {
		t.Fatalf("find session: %v", err)
	}
	return id
}

func TestRoute_StartTwoFactorRegistration_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	if got := postStartRegistrationRoute(t, buildRouteTestRouter(), nil); got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

// A second start replaces the first registration and ties the new one to the
// session that sent it; another user's registration is left alone.
func TestRoute_StartTwoFactorRegistration_reauthenticated_replacesRegistrationOfSession(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "start+2fa@ex.com", "start-other@ex.com"
	first := signupReauthenticated(t, router, email)
	second := loginAndGetCookie(t, router, email)
	other := signupReauthenticated(t, router, otherEmail)
	execRouteTestSQL(t, "UPDATE sessions SET reauthenticated_at = NOW() - INTERVAL '1 minute'")
	otherStart := postStartRegistrationRoute(t, router, other)
	if otherStart.code != http.StatusOK {
		t.Fatalf("other user's start = %+v, want 200", otherStart)
	}
	if got := postStartRegistrationRoute(t, router, first); got.code != http.StatusOK {
		t.Fatalf("first start = %+v, want 200", got)
	}

	got := postStartRegistrationRoute(t, router, second)

	if got.code != http.StatusOK {
		t.Fatalf("response = %+v, want 200", got)
	}
	if len(got.secret) != 32 || got.secret != strings.ToUpper(got.secret) || strings.Contains(got.secret, "=") {
		t.Errorf("secret = %q, want 32 uppercase Base32 characters without padding", got.secret)
	}
	wantURI := "otpauth://totp/AI%20Trial:start+2fa@ex.com?secret=" + got.secret +
		"&issuer=AI%20Trial&algorithm=SHA1&digits=6&period=30"
	if got.otpauthURI != wantURI {
		t.Errorf("otpauthUri = %q, want %q", got.otpauthURI, wantURI)
	}
	regs := storedRegistrations(t, email)
	if len(regs) != 1 {
		t.Fatalf("registrations = %+v, want one", regs)
	}
	if regs[0].secret != got.secret || regs[0].sessionID != sessionIDOf(t, second) {
		t.Errorf("registration = %+v, want the returned secret and the second session", regs[0])
	}
	if regs[0].lifetime != 10*time.Minute {
		t.Errorf("registration lifetime = %v, want 10m", regs[0].lifetime)
	}
	if others := storedRegistrations(t, otherEmail); len(others) != 1 || others[0].secret != otherStart.secret {
		t.Errorf("other user's registrations = %+v, want theirs unchanged", others)
	}
}

func TestRoute_StartTwoFactorRegistration_notReauthenticated_returns403(t *testing.T) {
	for name, sql := range map[string]string{
		caseNeverReauthenticated: sqlClearReauthentication,
		caseReauthExpired:        sqlExpireReauthentication,
	} {
		t.Run(name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			cookie := signupReauthenticated(t, router, testAliceEmail)
			execRouteTestSQL(t, sql)

			got := postStartRegistrationRoute(t, router, cookie)

			if got.code != http.StatusForbidden || got.body != reauthRequiredBody {
				t.Errorf("response = %+v, want 403 %s", got, reauthRequiredBody)
			}
			if regs := storedRegistrations(t, testAliceEmail); len(regs) != 0 {
				t.Errorf("registrations = %+v, want none", regs)
			}
		})
	}
}

func TestRoute_StartTwoFactorRegistration_conflict_returns409(t *testing.T) {
	cases := map[string]struct {
		sql    string
		detail string
	}{
		caseNoPassword: {"UPDATE users SET password_hash = NULL WHERE id = $1", "PASSWORD_REQUIRED"},
		"already enabled": {`INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, enabled_at)
			VALUES ($1, '\x00', 1, NOW())`, "TWO_FACTOR_ALREADY_ENABLED"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			cookie := signupReauthenticated(t, router, testAliceEmail)
			execRouteTestSQL(t, tc.sql, getUserIDFromCookie(t, router, cookie))

			got := postStartRegistrationRoute(t, router, cookie)

			if got.code != http.StatusConflict || !strings.Contains(got.body, `"code":"`+tc.detail+`"`) {
				t.Errorf("response = %+v, want 409 with %s", got, tc.detail)
			}
			if regs := storedRegistrations(t, testAliceEmail); len(regs) != 0 {
				t.Errorf("registrations = %+v, want none", regs)
			}
		})
	}
}
