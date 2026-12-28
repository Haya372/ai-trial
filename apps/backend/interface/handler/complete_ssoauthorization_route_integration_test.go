//go:build integration

package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/db"
	"github.com/Haya372/ai-trial/backend/infrastructure/repository"
	"github.com/Haya372/ai-trial/backend/interface/handler"
	"github.com/Haya372/ai-trial/backend/usecase"
	ssouc "github.com/Haya372/ai-trial/backend/usecase/sso"
)

const (
	callbackProvider = "stub"
	callbackPath     = "/auth/sso/stub/callback"
	codeVerifier     = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk" // 44-char unreserved
)

// stubIdP is a controllable IdentityProvider for integration tests.
type stubIdP struct {
	mu     sync.Mutex
	claims ssouc.IdPClaims
	err    error
}

func (s *stubIdP) BuildAuthorizationURL(
	context.Context, ssoauthorization.State, string, string, ssouc.AuthorizationURLOptions,
) (string, error) {
	return "https://stub.example/authorize", nil
}

func (s *stubIdP) ExchangeCode(_ context.Context, _, _, _ string) (ssouc.IdPClaims, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.claims, s.err
}

func (s *stubIdP) setClaims(c ssouc.IdPClaims) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims = c
}

type ssoCallbackTestDeps struct {
	router   *chi.Mux
	authRepo ssoauthorization.Repository
	idp      *stubIdP
}

func buildSSOCallbackTestRouter() ssoCallbackTestDeps {
	idp := &stubIdP{}
	registry := ssouc.NewIdentityProviderRegistry(map[string]ssouc.IdentityProvider{
		callbackProvider: idp,
	})

	txMgr := db.NewPgxTxManager(routeTestPool)
	authRepo := repository.NewSSOAuthorizationRepository(routeTestPool, testTracerProvider)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	identityRepo := repository.NewUserIdentityRepository(routeTestPool, testTracerProvider)
	linkRepo := repository.NewSSOLinkRequestRepository(routeTestPool, testTracerProvider)

	cmd := ssouc.NewCompleteAuthorizationCommand(
		registry, authRepo, identityRepo, userRepo, sessRepo, linkRepo, txMgr, usecase.RealClock{},
	)
	h, err := handler.NewSSOCallbackHandler(cmd, registry, noop.NewMeterProvider(), testLogger)
	if err != nil {
		panic("build SSO callback handler: " + err.Error())
	}

	r := chi.NewRouter()
	r.Post("/auth/sso/{provider}/callback", h.Callback)
	return ssoCallbackTestDeps{router: r, authRepo: authRepo, idp: idp}
}

// insertSSOAuthorization creates a valid authorization record for callbackProvider
// and returns its plaintext state.
func insertSSOAuthorization(t *testing.T, authRepo ssoauthorization.Repository) ssoauthorization.State {
	t.Helper()
	auth, state, err := ssoauthorization.Issue(callbackProvider, codeVerifier, time.Now())
	if err != nil {
		t.Fatalf("issue authorization: %v", err)
	}
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return authRepo.Create(ctx, auth)
	}); err != nil {
		t.Fatalf("store authorization: %v", err)
	}
	return state
}

func ssoCallbackReq(t *testing.T, code, state, cookieState string) *http.Request {
	t.Helper()
	body, err := json.Marshal(map[string]string{fieldCode: code, fieldState: state})
	if err != nil {
		t.Fatalf("marshal callback body: %v", err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, callbackPath, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: ssoStateCookieName, Value: cookieState})
	return req
}

func assertSSOStateCookieClearedInResponse(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == ssoStateCookieName && c.MaxAge < 0 {
			return
		}
	}
	t.Error("sso_state cookie should be cleared in response")
}

func userCountByEmail(t *testing.T, email string) int {
	t.Helper()
	var n int
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT COUNT(*) FROM users WHERE lower(email) = lower($1)", email,
	).Scan(&n); err != nil {
		t.Fatalf("count users: %v", err)
	}
	return n
}

func TestRoute_CompleteSSOAuthorization_linkedIdentity_returns200LoggedIn(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-alice", Email: testAliceEmail, EmailVerified: true, Name: "Alice"})

	state1 := insertSSOAuthorization(t, deps.authRepo)
	rec1 := httptest.NewRecorder()
	deps.router.ServeHTTP(rec1, ssoCallbackReq(t, "code1", state1.String(), state1.String()))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first callback expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var body1 map[string]string
	if err := json.NewDecoder(rec1.Body).Decode(&body1); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body1["status"] != statusRegistered {
		t.Fatalf("expected registered, got %q", body1["status"])
	}

	state2 := insertSSOAuthorization(t, deps.authRepo)
	rec2 := httptest.NewRecorder()
	deps.router.ServeHTTP(rec2, ssoCallbackReq(t, "code2", state2.String(), state2.String()))
	if rec2.Code != http.StatusOK {
		t.Fatalf("second callback expected 200, got %d: %s", rec2.Code, rec2.Body.String())
	}
	var body2 map[string]string
	if err := json.NewDecoder(rec2.Body).Decode(&body2); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body2["status"] != "logged_in" {
		t.Errorf("expected logged_in, got %q", body2["status"])
	}
	assertSSOStateCookieClearedInResponse(t, rec2)
	assertSessionCookieSet(t, rec2)
	for _, c := range rec2.Result().Cookies() {
		if c.Name == testSessionCookieName {
			assertSessionExistsInDB(t, c.Value)
			assertSessionIssuedViaSSO(t, c.Value)
			break
		}
	}
}

func TestRoute_CompleteSSOAuthorization_newAccount_returns200RegisteredWithSession(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-bob", Email: "bob@example.com", EmailVerified: true, Name: "Bob"})

	state := insertSSOAuthorization(t, deps.authRepo)
	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, ssoCallbackReq(t, "auth-code", state.String(), state.String()))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != statusRegistered {
		t.Errorf("status = %q, want registered", body["status"])
	}
	assertSSOStateCookieClearedInResponse(t, rec)
	assertSessionCookieSet(t, rec)
	assertSessionIssuedViaSSO(t, sessionCookieValue(t, rec))

	if n := userCountByEmail(t, "bob@example.com"); n != 1 {
		t.Errorf("user count = %d, want 1", n)
	}
	if n := authorizationCount(t); n != 0 {
		t.Errorf("authorization count = %d, want 0 (record should be deleted)", n)
	}
}

func TestRoute_CompleteSSOAuthorization_emailMatchesPasswordAccount_returns200LinkRequired(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()

	routerWithSignup := buildRouteTestRouter()
	cookie := signupAndGetCookie(t, routerWithSignup, "carol@example.com")
	carolID := getUserIDFromCookie(t, routerWithSignup, cookie)

	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-carol", Email: "carol@example.com", EmailVerified: true})
	state := insertSSOAuthorization(t, deps.authRepo)
	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, ssoCallbackReq(t, "code", state.String(), state.String()))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != statusLinkRequired {
		t.Errorf("status = %q, want link_required", body["status"])
	}
	if body["email"] != "carol@example.com" {
		t.Errorf("email = %q, want carol@example.com", body["email"])
	}
	assertSSOStateCookieClearedInResponse(t, rec)
	assertSSOLinkCookieSet(t, rec)
	if n := userCountByEmail(t, "carol@example.com"); n != 1 {
		t.Errorf("user count = %d, want 1", n)
	}
	if n := sessionCountFor(t, "carol@example.com"); n != 1 {
		t.Errorf("session count = %d, want 1 (from signup only)", n)
	}
	_ = carolID
}

func TestRoute_CompleteSSOAuthorization_stateReuse_returns400(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-dave", Email: "dave@example.com", EmailVerified: true})

	state := insertSSOAuthorization(t, deps.authRepo)

	rec1 := httptest.NewRecorder()
	deps.router.ServeHTTP(rec1, ssoCallbackReq(t, "code", state.String(), state.String()))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first callback expected 200, got %d: %s", rec1.Code, rec1.Body.String())
	}

	rec2 := httptest.NewRecorder()
	deps.router.ServeHTTP(rec2, ssoCallbackReq(t, "code", state.String(), state.String()))
	if rec2.Code != http.StatusBadRequest {
		t.Errorf("second callback expected 400, got %d: %s", rec2.Code, rec2.Body.String())
	}
}

func TestRoute_CompleteSSOAuthorization_reauthWithoutSession_returns401(t *testing.T) {
	setupSSORouteTest(t)
	signupAndGetCookie(t, buildRouteTestRouter(), testAliceEmail)
	var userID uuid.UUID
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT id FROM users WHERE email = $1", testAliceEmail).Scan(&userID); err != nil {
		t.Fatalf("query user id: %v", err)
	}
	const idpEmail = "reauth-new@example.com"
	deps := buildSSOCallbackTestRouter()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-reauth", Email: idpEmail, EmailVerified: true})
	auth, state, err := ssoauthorization.IssueForReauth(callbackProvider, codeVerifier, userID, time.Now())
	if err != nil {
		t.Fatalf("issue reauth authorization: %v", err)
	}
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return deps.authRepo.Create(ctx, auth)
	}); err != nil {
		t.Fatalf("store reauth authorization: %v", err)
	}

	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, ssoCallbackReq(t, "code", state.String(), state.String()))

	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "UNAUTHORIZED") {
		t.Errorf("response = %d %s, want 401 with UNAUTHORIZED", rec.Code, rec.Body.String())
	}
	assertSSOStateCookieClearedInResponse(t, rec)
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName {
			t.Error("session cookie must not be set")
		}
	}
	if n := userCountByEmail(t, idpEmail); n != 0 {
		t.Errorf("users registered with the IdP email = %d, want 0", n)
	}
}

func TestRoute_CompleteSSOAuthorization_emailDifferentCase_linkRequired(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()

	routerWithSignup := buildRouteTestRouter()
	signupAndGetCookie(t, routerWithSignup, "eve@example.com")

	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-eve", Email: "EVE@EXAMPLE.COM", EmailVerified: true})
	state := insertSSOAuthorization(t, deps.authRepo)
	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, ssoCallbackReq(t, "code", state.String(), state.String()))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != statusLinkRequired {
		t.Errorf("status = %q, want link_required", body["status"])
	}
}

func TestRoute_CompleteSSOAuthorization_concurrentSameSub_oneRegisteredOneLoggedIn(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: "sub-frank", Email: "frank@example.com", EmailVerified: true})

	state1 := insertSSOAuthorization(t, deps.authRepo)
	state2 := insertSSOAuthorization(t, deps.authRepo)

	type result struct {
		code int
		body string
	}
	results := make(chan result, 2)

	for _, st := range []ssoauthorization.State{state1, state2} {
		// Built here: the helper calls t.Fatalf, which must run on the test goroutine.
		req := ssoCallbackReq(t, fmt.Sprintf("code-%s", st), st.String(), st.String())
		go func() {
			rec := httptest.NewRecorder()
			deps.router.ServeHTTP(rec, req)
			results <- result{code: rec.Code, body: rec.Body.String()}
		}()
	}

	r1, r2 := <-results, <-results

	statuses := map[string]int{}
	for _, r := range []result{r1, r2} {
		if r.code != http.StatusOK {
			t.Errorf("expected 200, got %d: %s", r.code, r.body)
			continue
		}
		var b map[string]string
		if err := json.Unmarshal([]byte(r.body), &b); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		statuses[b["status"]]++
	}
	if statuses[statusRegistered] != 1 || statuses["logged_in"] != 1 {
		t.Errorf("expected one registered and one logged_in, got %v", statuses)
	}
	if n := userCountByEmail(t, "frank@example.com"); n != 1 {
		t.Errorf("user count = %d, want 1", n)
	}
}

func TestRoute_CompleteSSOAuthorization_concurrentDifferentSubs_oneRegisteredOneConflict(t *testing.T) {
	setupSSORouteTest(t)

	idpA := &stubIdP{}
	idpA.setClaims(ssouc.IdPClaims{Subject: "sub-grace-a", Email: "grace@example.com", EmailVerified: true})
	idpB := &stubIdP{}
	idpB.setClaims(ssouc.IdPClaims{Subject: "sub-grace-b", Email: "grace@example.com", EmailVerified: true})

	registry := ssouc.NewIdentityProviderRegistry(map[string]ssouc.IdentityProvider{
		"stubA": idpA,
		"stubB": idpB,
	})

	txMgr := db.NewPgxTxManager(routeTestPool)
	authRepo := repository.NewSSOAuthorizationRepository(routeTestPool, testTracerProvider)
	userRepo := repository.NewUserRepository(routeTestPool, testTracerProvider)
	sessRepo := repository.NewSessionRepository(routeTestPool, testTracerProvider)
	identityRepo := repository.NewUserIdentityRepository(routeTestPool, testTracerProvider)
	linkRepo := repository.NewSSOLinkRequestRepository(routeTestPool, testTracerProvider)

	cmd := ssouc.NewCompleteAuthorizationCommand(
		registry, authRepo, identityRepo, userRepo, sessRepo, linkRepo, txMgr, usecase.RealClock{},
	)
	h, err := handler.NewSSOCallbackHandler(cmd, registry, noop.NewMeterProvider(), testLogger)
	if err != nil {
		t.Fatalf("build SSO callback handler: %v", err)
	}

	r := chi.NewRouter()
	r.Post("/auth/sso/{provider}/callback", h.Callback)

	authA, stateA, err2 := ssoauthorization.Issue("stubA", codeVerifier, time.Now())
	if err2 != nil {
		t.Fatalf("issue authA: %v", err2)
	}
	authB, stateB, err3 := ssoauthorization.Issue("stubB", codeVerifier, time.Now())
	if err3 != nil {
		t.Fatalf("issue authB: %v", err3)
	}
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		if err := authRepo.Create(ctx, authA); err != nil {
			return err
		}
		return authRepo.Create(ctx, authB)
	}); err != nil {
		t.Fatalf("store authorizations: %v", err)
	}

	type result struct {
		code int
		body string
	}
	results := make(chan result, 2)

	// Built here: the helper calls t.Fatalf, which must run on the test goroutine.
	reqA := ssoCallbackReqForProvider(t, "stubA", "codeA", stateA.String(), stateA.String())
	reqB := ssoCallbackReqForProvider(t, "stubB", "codeB", stateB.String(), stateB.String())
	go func() {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, reqA)
		results <- result{code: rec.Code, body: rec.Body.String()}
	}()
	go func() {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, reqB)
		results <- result{code: rec.Code, body: rec.Body.String()}
	}()

	r1, r2 := <-results, <-results

	statuses := map[string]int{}
	for _, res := range []result{r1, r2} {
		switch res.code {
		case http.StatusOK:
			var b map[string]string
			if err := json.Unmarshal([]byte(res.body), &b); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			statuses[b["status"]]++
		case http.StatusConflict:
			statuses["conflict"]++
		default:
			t.Errorf("unexpected status %d: %s", res.code, res.body)
		}
	}

	if statuses[statusRegistered] != 1 || statuses["conflict"] != 1 {
		t.Errorf("expected one registered and one conflict (409), got %v", statuses)
	}
	if n := userCountByEmail(t, "grace@example.com"); n != 1 {
		t.Errorf("user count = %d, want 1", n)
	}
}

func ssoCallbackReqForProvider(t *testing.T, provider, code, state, cookieState string) *http.Request {
	t.Helper()
	body, err := json.Marshal(map[string]string{fieldCode: code, fieldState: state})
	if err != nil {
		t.Fatalf("marshal callback body: %v", err)
	}
	path := fmt.Sprintf("/auth/sso/%s/callback", provider)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: ssoStateCookieName, Value: cookieState})
	// Set chi routing context so chi.URLParam works
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", provider)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	return req
}

// registerSSOUser signs up a passwordless user through the SSO callback
// (registered) and returns the session cookie it issued.
func registerSSOUser(t *testing.T, deps ssoCallbackTestDeps, subject, email string) *http.Cookie {
	t.Helper()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: subject, Email: email, EmailVerified: true, Name: "SSO User"})
	state := insertSSOAuthorization(t, deps.authRepo)
	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, ssoCallbackReq(t, "auth-code", state.String(), state.String()))
	if rec.Code != http.StatusOK {
		t.Fatalf("register via SSO: status %d: %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName && c.Value != "" {
			return c
		}
	}
	t.Fatal("register via SSO: no session cookie")
	return nil
}

// Runs the reauth write path against the real database, so a write outside a
// transaction would fail here.
func TestRoute_CompleteSSOAuthorization_reauthSuccess_returns200AndMarksSession(t *testing.T) {
	setupSSORouteTest(t)
	deps := buildSSOCallbackTestRouter()
	const (
		subject = "sub-reauth-ok"
		email   = "reauth-ok@example.com"
	)
	sessionCookie := registerSSOUser(t, deps, subject, email)
	var userID uuid.UUID
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT id FROM users WHERE email = $1", email).Scan(&userID); err != nil {
		t.Fatalf("query user id: %v", err)
	}

	auth, state, err := ssoauthorization.IssueForReauth(callbackProvider, codeVerifier, userID, time.Now())
	if err != nil {
		t.Fatalf("issue reauth authorization: %v", err)
	}
	if err := db.NewPgxTxManager(routeTestPool).RunInTx(context.Background(), func(ctx context.Context) error {
		return deps.authRepo.Create(ctx, auth)
	}); err != nil {
		t.Fatalf("store reauth authorization: %v", err)
	}
	authTime := time.Now()
	deps.idp.setClaims(ssouc.IdPClaims{Subject: subject, Email: email, EmailVerified: true, AuthTime: &authTime})

	req := ssoCallbackReq(t, "auth-code", state.String(), state.String())
	req.AddCookie(sessionCookie)
	rec := httptest.NewRecorder()
	deps.router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "reauthenticated" {
		t.Errorf("status = %q, want reauthenticated", body["status"])
	}
	assertSSOStateCookieClearedInResponse(t, rec)
	for _, c := range rec.Result().Cookies() {
		if c.Name == testSessionCookieName || c.Name == ssoLinkCookieName {
			t.Errorf("cookie %s must not be set for reauth", c.Name)
		}
	}

	var marked bool
	if err := routeTestPool.QueryRow(context.Background(),
		"SELECT reauthenticated_at IS NOT NULL FROM sessions WHERE user_id = $1", userID).Scan(&marked); err != nil {
		t.Fatalf("query session: %v", err)
	}
	if !marked {
		t.Error("sessions.reauthenticated_at was not set")
	}
	if n := authorizationCount(t); n != 0 {
		t.Errorf("authorization count = %d, want 0 (record should be deleted)", n)
	}
}
