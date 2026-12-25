//go:build integration

package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

type enableRouteResult struct {
	code          int
	body          string
	recoveryCodes []string
}

func postEnableTwoFactorRoute(t *testing.T, router *chi.Mux, cookie *http.Cookie, code string) enableRouteResult {
	t.Helper()
	body, err := json.Marshal(map[string]string{fieldCode: code})
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, twoFactorPath, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	res := enableRouteResult{code: rec.Code, body: strings.TrimSpace(rec.Body.String())}
	if rec.Code == http.StatusOK {
		var decoded struct {
			RecoveryCodes []string `json:"recoveryCodes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("decode body %q: %v", res.body, err)
		}
		res.recoveryCodes = decoded.RecoveryCodes
	}
	return res
}

func startedRegistration(t *testing.T, router *chi.Mux, email string) (*http.Cookie, string) {
	t.Helper()
	cookie := signupReauthenticated(t, router, email)
	started := postStartRegistrationRoute(t, router, cookie)
	if started.code != http.StatusOK {
		t.Fatalf("start = %+v, want 200", started)
	}
	return cookie, started.secret
}

func routeTestCodeAt(t *testing.T, secret string, at time.Time) string {
	t.Helper()
	code, err := pqtotp.GenerateCodeCustom(secret, at, pqtotp.ValidateOpts{
		Period: totp.PeriodSeconds, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		t.Fatalf("GenerateCodeCustom: %v", err)
	}
	return code
}

func countRouteTestRows(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

func credentialCount(t *testing.T, userID string) int {
	t.Helper()
	return countRouteTestRows(t, "SELECT COUNT(*) FROM user_totp_credentials WHERE user_id = $1", userID)
}

func registrationCount(t *testing.T, userID string) int {
	t.Helper()
	return countRouteTestRows(t, "SELECT COUNT(*) FROM totp_registrations WHERE user_id = $1", userID)
}

func TestRoute_EnableTwoFactorAuthentication_withoutSession_returns401(t *testing.T) {
	setupRouteTest(t)

	got := postEnableTwoFactorRoute(t, buildRouteTestRouter(), nil, "123456")

	if got.code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401: %s", got.code, got.body)
	}
}

// A second user's registration shows that only this user's rows change.
func TestRoute_EnableTwoFactorAuthentication_matchingCode_enablesAndReturnsRecoveryCodes(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	const email, otherEmail = "enable@ex.com", "enable-other@ex.com"
	cookie, secret := startedRegistration(t, router, email)
	other, _ := startedRegistration(t, router, otherEmail)
	userID := getUserIDFromCookie(t, router, cookie)
	otherID := getUserIDFromCookie(t, router, other)

	now := time.Now()
	got := postEnableTwoFactorRoute(t, router, cookie, routeTestCodeAt(t, secret, now))

	if got.code != http.StatusOK {
		t.Fatalf("response = %+v, want 200", got)
	}
	format := regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{5}-[0-9a-hjkmnp-tv-z]{5}$`)
	if len(got.recoveryCodes) != 10 {
		t.Fatalf("recoveryCodes = %v, want 10", got.recoveryCodes)
	}
	for _, c := range got.recoveryCodes {
		if !format.MatchString(c) {
			t.Errorf("recovery code %q is not in xxxxx-xxxxx Crockford Base32", c)
		}
	}

	var step int64
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT last_used_time_step FROM user_totp_credentials WHERE user_id = $1", userID,
	).Scan(&step); err != nil {
		t.Fatalf("find credential: %v", err)
	}
	// A step boundary crossed during the request does not change this: the
	// code then matches as the previous step, which is its own.
	if want := totp.TimeStepAt(now); step != want {
		t.Errorf("last_used_time_step = %d, want the step of the code %d", step, want)
	}
	uid := uuid.MustParse(userID)
	hash, err := routeTestHasher.Hash(uid, strings.ReplaceAll(got.recoveryCodes[0], "-", ""), 1)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if n := countRouteTestRows(t, "SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1", userID); n != 10 {
		t.Errorf("stored recovery codes = %d, want 10", n)
	}
	if n := countRouteTestRows(t, "SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = $1 AND code_hash = $2",
		userID, hash.String()); n != 1 {
		t.Errorf("stored codes matching the returned one = %d, want 1", n)
	}
	if n := countRouteTestRows(t, `SELECT COUNT(*) FROM email_notifications
		WHERE user_id = $1 AND kind = 'two_factor_enabled' AND recipient_email = $2
		AND template_params->>'resetRequestUrl' = $3`,
		userID, email, routeTestWebAppOrigin+"/password-reset/request"); n != 1 {
		t.Errorf("two_factor_enabled emails = %d, want 1", n)
	}
	if n := registrationCount(t, userID); n != 0 {
		t.Errorf("registrations = %d, want deleted", n)
	}

	if n := credentialCount(t, otherID); n != 0 {
		t.Errorf("other user's credentials = %d, want none", n)
	}
	if n := registrationCount(t, otherID); n != 1 {
		t.Errorf("other user's registrations = %d, want theirs kept", n)
	}
}

func TestRoute_EnableTwoFactorAuthentication_wrongCode_returns400KeepingRegistration(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie, secret := startedRegistration(t, router, testAliceEmail)
	userID := getUserIDFromCookie(t, router, cookie)

	// Two steps back is outside the accepted window (SPEC-016).
	got := postEnableTwoFactorRoute(t, router, cookie,
		routeTestCodeAt(t, secret, time.Now().Add(-2*totp.PeriodSeconds*time.Second)))

	const want = `{"code":"VALIDATION_ERROR","message":"Validation failed",` +
		`"details":[{"field":"code","code":"CODE_MISMATCH","message":"Code is incorrect"}]}`
	if got.code != http.StatusBadRequest || got.body != want {
		t.Errorf("response = %+v, want 400 %s", got, want)
	}
	if n := registrationCount(t, userID); n != 1 {
		t.Errorf("registrations = %d, want kept", n)
	}
	if n := credentialCount(t, userID); n != 0 {
		t.Errorf("credentials = %d, want none", n)
	}
	if n := countRouteTestRows(t, "SELECT failed_login_count FROM users WHERE id = $1", userID); n != 0 {
		t.Errorf("failed_login_count = %d, want 0", n)
	}
}

func TestRoute_EnableTwoFactorAuthentication_codeNotSixDigits_returns400InvalidFormat(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie, _ := startedRegistration(t, router, testAliceEmail)

	got := postEnableTwoFactorRoute(t, router, cookie, "12345")

	if got.code != http.StatusBadRequest || !strings.Contains(got.body, `"code":"INVALID_FORMAT"`) {
		t.Errorf("response = %+v, want 400 INVALID_FORMAT", got)
	}
}

func TestRoute_EnableTwoFactorAuthentication_registrationNotConfirmable_returns410(t *testing.T) {
	const goneBody = `{"code":"GONE","message":"The registration has expired"}`
	cases := map[string]func(t *testing.T, router *chi.Mux, cookie *http.Cookie) *http.Cookie{
		resultEnableExpired: func(t *testing.T, _ *chi.Mux, cookie *http.Cookie) *http.Cookie {
			t.Helper()
			execRouteTestSQL(t, `UPDATE totp_registrations
				SET created_at = NOW() - INTERVAL '11 minutes', expires_at = NOW() - INTERVAL '1 minute'`)
			return cookie
		},
		"another session": func(t *testing.T, router *chi.Mux, _ *http.Cookie) *http.Cookie {
			t.Helper()
			return loginAndGetCookie(t, router, testAliceEmail)
		},
		"no registration": func(t *testing.T, _ *chi.Mux, cookie *http.Cookie) *http.Cookie {
			t.Helper()
			execRouteTestSQL(t, "DELETE FROM totp_registrations")
			return cookie
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			setupRouteTest(t)
			router := buildRouteTestRouter()
			cookie, secret := startedRegistration(t, router, testAliceEmail)
			sender := arrange(t, router, cookie)

			got := postEnableTwoFactorRoute(t, router, sender, routeTestCodeAt(t, secret, time.Now()))

			if got.code != http.StatusGone || got.body != goneBody {
				t.Errorf("response = %+v, want 410 %s", got, goneBody)
			}
			if n := credentialCount(t, getUserIDFromCookie(t, router, cookie)); n != 0 {
				t.Errorf("credentials = %d, want none", n)
			}
		})
	}
}

func TestRoute_EnableTwoFactorAuthentication_alreadyEnabled_returns409(t *testing.T) {
	setupRouteTest(t)
	router := buildRouteTestRouter()
	cookie, secret := startedRegistration(t, router, testAliceEmail)
	execRouteTestSQL(t, `INSERT INTO user_totp_credentials (user_id, encrypted_secret, key_version, enabled_at)
		VALUES ($1, '\x00', 1, NOW())`, getUserIDFromCookie(t, router, cookie))

	got := postEnableTwoFactorRoute(t, router, cookie, routeTestCodeAt(t, secret, time.Now()))

	if got.code != http.StatusConflict || !strings.Contains(got.body, `"code":"TWO_FACTOR_ALREADY_ENABLED"`) {
		t.Errorf("response = %+v, want 409 TWO_FACTOR_ALREADY_ENABLED", got)
	}
}
