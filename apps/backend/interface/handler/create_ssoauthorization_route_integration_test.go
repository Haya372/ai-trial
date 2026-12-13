//go:build integration

package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	mw "github.com/Haya372/ai-trial/backend/interface/middleware"
	"github.com/Haya372/ai-trial/backend/usecase"
	"github.com/Haya372/ai-trial/backend/usecase/ratelimit"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const ssoAuthzRouteIdPURL = "https://idp.example.com/authorize"

var (
	errStubIdPDiscovery = errors.New("discovery failed")
	errStubIdPNotUsed   = errors.New("not used")
)

// stubRouteIdP stands in for the IdP so the route test does not depend on a
// running OIDC server; the OIDC implementation has its own tests.
type stubRouteIdP struct {
	err error
}

func (s stubRouteIdP) BuildAuthorizationURL(
	context.Context, ssoauthorization.State, string, string, ssouc.AuthorizationURLOptions,
) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	return ssoAuthzRouteIdPURL, nil
}

func (stubRouteIdP) ExchangeCode(context.Context, string, string, string) (ssouc.IdPClaims, error) {
	return ssouc.IdPClaims{}, errStubIdPNotUsed
}

func buildSSOAuthorizationTestRouter(idpErr error, limiter ratelimit.Limiter) *chi.Mux {
	registry := ssouc.NewIdentityProviderRegistry(map[string]ssouc.IdentityProvider{
		testSSOProvider: stubRouteIdP{err: idpErr},
	})
	create := ssouc.NewCreateAuthorizationCommand(
		registry,
		repository.NewSSOAuthorizationRepository(routeTestPool, testTracerProvider),
		db.NewPgxTxManager(routeTestPool),
		limiter,
		usecase.RealClock{},
		testLogger,
	)
	h := handler.NewSSOAuthorizationHandler(create, testLogger)
	r := chi.NewRouter()
	r.Use(mw.ClientIP(nil))
	// Same middleware as container.go: reauth reads the session user (SPEC-014).
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	r.With(mw.OptionalAuth(sessRepo, userRepo, testLogger)).
		Post("/auth/sso/{provider}/authorizations", h.CreateAuthorization)
	return r
}

func postSSOAuthorization(t *testing.T, router *chi.Mux, provider, remoteAddr string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/sso/"+provider+"/authorizations", nil)
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func ssoStateCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookieName {
			return c
		}
	}
	t.Fatalf("sso_state cookie not set; cookies = %v", rec.Result().Cookies())
	return nil
}

func TestRoute_CreateSSOAuthorization_mockProvider_returns200AndSavesHashedState(t *testing.T) {
	setupSSORouteTest(t)
	router := buildSSOAuthorizationTestRouter(nil, newMemoryLimiter())

	before := time.Now()
	rec := postSSOAuthorization(t, router, testSSOProvider, "192.0.2.30:5000")

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(body) != 1 || body["authorizationUrl"] != ssoAuthzRouteIdPURL {
		t.Errorf("body = %v, want only authorizationUrl %s", body, ssoAuthzRouteIdPURL)
	}
	c := ssoStateCookie(t, rec)
	if c.Value == "" || c.Path != "/" || c.MaxAge != 600 ||
		!c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie = %+v, want non-empty value; Path=/; Max-Age=600; HttpOnly; Secure; SameSite=Lax", c)
	}

	var provider, savedVerifier, nonce string
	var createdAt, expiresAt time.Time
	err := routeTestPool.QueryRow(t.Context(),
		"SELECT provider, code_verifier, nonce, created_at, expires_at FROM sso_authorizations WHERE state_hash = $1",
		ssoauthorization.NewState(c.Value).Hash().String(),
	).Scan(&provider, &savedVerifier, &nonce, &createdAt, &expiresAt)
	if err != nil {
		t.Fatalf("saved row for the cookie's state not found: %v", err)
	}
	if provider != testSSOProvider || savedVerifier == "" || nonce == "" {
		t.Errorf("row = provider %q, code_verifier len %d, nonce len %d", provider, len(savedVerifier), len(nonce))
	}
	if createdAt.Before(before.Add(-time.Second)) || !expiresAt.Equal(createdAt.Add(10*time.Minute)) {
		t.Errorf("created_at = %v, expires_at = %v, want created now and expiring 10 minutes later", createdAt, expiresAt)
	}
	if n := authorizationCount(t); n != 1 {
		t.Errorf("sso_authorizations rows = %d, want 1", n)
	}
}

func TestRoute_CreateSSOAuthorization_unknownProvider_returns400WithoutSaving(t *testing.T) {
	setupSSORouteTest(t)
	router := buildSSOAuthorizationTestRouter(nil, newMemoryLimiter())

	rec := postSSOAuthorization(t, router, "google", "192.0.2.31:5000")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != codeValidationError {
		t.Errorf("code = %q, want VALIDATION_ERROR", code)
	}
	if n := authorizationCount(t); n != 0 {
		t.Errorf("sso_authorizations rows = %d, want 0", n)
	}
}

func TestRoute_CreateSSOAuthorization_idpFails_returns502WithoutSaving(t *testing.T) {
	setupSSORouteTest(t)
	router := buildSSOAuthorizationTestRouter(errStubIdPDiscovery, newMemoryLimiter())

	rec := postSSOAuthorization(t, router, testSSOProvider, "192.0.2.32:5000")

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != "IDP_ERROR" {
		t.Errorf("code = %q, want IDP_ERROR", code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Errorf("cookies = %v, want none", rec.Result().Cookies())
	}
	if n := authorizationCount(t); n != 0 {
		t.Errorf("sso_authorizations rows = %d, want 0", n)
	}
}

func TestRoute_CreateSSOAuthorization_31stFromSameIP_returns429WithRetryAfter(t *testing.T) {
	setupSSORouteTest(t)
	router := buildSSOAuthorizationTestRouter(nil, newMemoryLimiter())

	for i := range 30 {
		if rec := postSSOAuthorization(t, router, testSSOProvider, "192.0.2.33:5000"); rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d: %s", i+1, rec.Code, rec.Body.String())
		}
	}

	rec := postSSOAuthorization(t, router, testSSOProvider, "192.0.2.33:6000")

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
	if code, _ := decodeErrorBody(t, rec); code != "TOO_MANY_REQUESTS" {
		t.Errorf("code = %q, want TOO_MANY_REQUESTS", code)
	}
	secs, err := strconv.Atoi(rec.Header().Get("Retry-After"))
	if err != nil || secs < 1 || secs > 600 {
		t.Errorf("Retry-After = %q, want 1..600 seconds", rec.Header().Get("Retry-After"))
	}
	if n := authorizationCount(t); n != 30 {
		t.Errorf("sso_authorizations rows = %d, want 30", n)
	}

	if rec := postSSOAuthorization(t, router, testSSOProvider, "192.0.2.34:5000"); rec.Code != http.StatusOK {
		t.Errorf("another IP: expected 200, got %d", rec.Code)
	}
}

func TestRoute_CreateSSOAuthorization_failedRequestsDoNotCount_returns200After30Failures(t *testing.T) {
	setupSSORouteTest(t)
	limiter := newMemoryLimiter()

	failing := buildSSOAuthorizationTestRouter(errStubIdPDiscovery, limiter)
	for i := range 30 {
		if rec := postSSOAuthorization(t, failing, testSSOProvider, "192.0.2.35:5000"); rec.Code != http.StatusBadGateway {
			t.Fatalf("failing request %d: expected 502, got %d: %s", i+1, rec.Code, rec.Body.String())
		}
	}

	rec := postSSOAuthorization(t, buildSSOAuthorizationTestRouter(nil, limiter), testSSOProvider, "192.0.2.35:5000")
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 after 30 failed requests, got %d: %s", rec.Code, rec.Body.String())
	}
}

// --- reauth: saved with purpose and the session user (SPEC-014) ---

// Runs the reauth save against the real database, so a write outside a
// transaction would fail here (ADR-047).
func TestRoute_CreateSSOAuthorization_reauth_returns200AndSavesPurposeAndUser(t *testing.T) {
	setupSSORouteTest(t)
	const email = "reauth-authz@example.com"
	sessionCookie := signupAndGetCookie(t, buildRouteTestRouter(), email)
	execRouteTestSQL(t, "UPDATE users SET password_hash = NULL WHERE email = $1", email)
	var userID uuid.UUID
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT id FROM users WHERE email = $1", email).Scan(&userID); err != nil {
		t.Fatalf("query user id: %v", err)
	}
	router := buildSSOAuthorizationTestRouter(nil, newMemoryLimiter())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost,
		"/auth/sso/"+testSSOProvider+"/authorizations", strings.NewReader(`{"purpose":"reauth"}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "192.0.2.10:1234"
	req.AddCookie(sessionCookie)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	c := ssoStateCookie(t, rec)
	var purpose string
	var savedUserID uuid.UUID
	if err := routeTestPool.QueryRow(t.Context(),
		"SELECT purpose, user_id FROM sso_authorizations WHERE state_hash = $1",
		ssoauthorization.NewState(c.Value).Hash().String(),
	).Scan(&purpose, &savedUserID); err != nil {
		t.Fatalf("saved row for the cookie's state not found: %v", err)
	}
	if purpose != string(ssoauthorization.PurposeReauth) || savedUserID != userID {
		t.Errorf("row = purpose %q, user_id %s; want reauth, %s", purpose, savedUserID, userID)
	}
}
