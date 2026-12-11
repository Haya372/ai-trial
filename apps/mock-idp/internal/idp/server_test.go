package idp_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Haya372/ai-trial/mock-idp/internal/idp"
)

const (
	testIssuer   = "http://localhost:9400"
	testClientID = "ai-trial"
	// Characters that RFC 6749 section 2.3.1 form-encodes in HTTP Basic credentials.
	testClientSecret = "s3cr+t/%x y" //nolint:gosec // G101: a fixture for the test server, not a real credential.
	testRedirectURI  = "http://localhost:4173/sso/callback"
	testVerifier     = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	testState        = "state-123"
	testNonce        = "nonce-456"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }

type testServer struct {
	handler http.Handler
	signer  *idp.Signer
	clock   *fakeClock
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()

	signer := idp.NewSigner(newTestKey(t))
	clock := &fakeClock{now: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	cfg := idp.Config{
		Issuer:       testIssuer,
		ClientID:     testClientID,
		ClientSecret: testClientSecret,
		RedirectURIs: []string{"http://localhost:5173/sso/callback", testRedirectURI},
	}

	return &testServer{handler: idp.NewServer(cfg, signer, clock.Now), signer: signer, clock: clock}
}

func (s *testServer) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)

	return rec
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authorizeParams() url.Values {
	return url.Values{
		"response_type":         {"code"},
		"client_id":             {testClientID},
		"redirect_uri":          {testRedirectURI},
		"scope":                 {"openid email profile"},
		"state":                 {testState},
		"nonce":                 {testNonce},
		"code_challenge":        {challenge(testVerifier)},
		"code_challenge_method": {"S256"},
	}
}

func getRequest(target string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
}

func postForm(target string, form url.Values) *http.Request {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	return req
}

func loginForm(email, name string, emailVerified bool) url.Values {
	form := authorizeParams()
	form.Set("action", "login")
	form.Set("email", email)
	form.Set("name", name)

	if emailVerified {
		form.Set("email_verified", "on")
	}

	return form
}

// redirectQuery asserts a redirect to the registered redirect URI and returns its query.
func redirectQuery(t *testing.T, rec *httptest.ResponseRecorder) url.Values {
	t.Helper()

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, http.StatusFound, rec.Body)
	}

	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse Location: %v", err)
	}

	if got := loc.Scheme + "://" + loc.Host + loc.Path; got != testRedirectURI {
		t.Fatalf("redirected to %q, want %q", got, testRedirectURI)
	}

	return loc.Query()
}

// login submits the authorization form and returns the issued code.
func (s *testServer) login(t *testing.T, form url.Values) string {
	t.Helper()

	q := redirectQuery(t, s.do(postForm("/authorize", form)))

	code := q.Get("code")
	if code == "" || q.Get("state") != testState {
		t.Fatalf("redirect query = %v, want a code and state %q", q, testState)
	}

	return code
}

func tokenForm(code, verifier string) url.Values {
	return url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {testRedirectURI},
		"code_verifier": {verifier},
	}
}

func tokenRequest(form url.Values) *http.Request {
	req := postForm("/token", form)
	// Encoded the way golang.org/x/oauth2 does with AuthStyleInHeader.
	req.SetBasicAuth(url.QueryEscape(testClientID), url.QueryEscape(testClientSecret))

	return req
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	IDToken     string `json:"id_token"`
	Error       string `json:"error"`
}

func decodeToken(t *testing.T, rec *httptest.ResponseRecorder) tokenResponse {
	t.Helper()

	var res tokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal token response %q: %v", rec.Body, err)
	}

	return res
}

func idTokenClaims(t *testing.T, idToken string) map[string]any {
	t.Helper()

	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		t.Fatalf("id_token has %d segments, want 3", len(parts))
	}

	var claims map[string]any
	decodeSegment(t, parts[1], &claims)

	return claims
}

func TestDiscovery_ReturnsEndpointsUnderIssuer(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(getRequest("/.well-known/openid-configuration"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var doc struct {
		Issuer                string   `json:"issuer"`
		AuthorizationEndpoint string   `json:"authorization_endpoint"`
		TokenEndpoint         string   `json:"token_endpoint"`
		JWKSURI               string   `json:"jwks_uri"`
		SigningAlgs           []string `json:"id_token_signing_alg_values_supported"`
		ChallengeMethods      []string `json:"code_challenge_methods_supported"`
		Claims                []string `json:"claims_supported"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if doc.Issuer != testIssuer ||
		doc.AuthorizationEndpoint != testIssuer+"/authorize" ||
		doc.TokenEndpoint != testIssuer+"/token" ||
		doc.JWKSURI != testIssuer+"/jwks" {
		t.Errorf("discovery = %+v, want endpoints under %q", doc, testIssuer)
	}

	if strings.Join(doc.SigningAlgs, ",") != "RS256" || strings.Join(doc.ChallengeMethods, ",") != "S256" {
		t.Errorf("algs = %v, challenge methods = %v, want [RS256] and [S256]", doc.SigningAlgs, doc.ChallengeMethods)
	}

	if !slices.Contains(doc.Claims, "auth_time") {
		t.Errorf("claims_supported = %v, want auth_time", doc.Claims)
	}
}

func TestJWKS_ReturnsSignerKey(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(getRequest("/jwks"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var got idp.JWKS
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if len(got.Keys) != 1 || got.Keys[0] != s.signer.JWKS().Keys[0] {
		t.Errorf("JWKS = %+v, want %+v", got, s.signer.JWKS())
	}
}

func TestAuthorize_ValidRequest_ShowsLoginForm(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(getRequest("/authorize?" + authorizeParams().Encode()))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}

	body := rec.Body.String()
	for _, want := range []string{
		`name="email"`,
		`name="name"`,
		`name="email_verified" checked`,
		`name="action" value="login"`,
		`name="action" value="cancel"`,
		`value="` + testState + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("form does not contain %q", want)
		}
	}
}

func TestAuthorize_UnregisteredClientOrRedirectURI_Returns400WithoutRedirect(t *testing.T) {
	cases := map[string]func(url.Values){
		"unknown client_id":         func(p url.Values) { p.Set("client_id", "other") },
		"unregistered redirect_uri": func(p url.Values) { p.Set("redirect_uri", "https://evil.example.com/cb") },
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			s := newTestServer(t)
			params := authorizeParams()
			mutate(params)

			for _, req := range []*http.Request{
				getRequest("/authorize?" + params.Encode()),
				postForm("/authorize", func() url.Values { params.Set("action", "cancel"); return params }()),
			} {
				rec := s.do(req)
				if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
					t.Errorf("%s %s: status = %d, Location = %q, want 400 and no redirect",
						req.Method, name, rec.Code, rec.Header().Get("Location"))
				}
			}
		})
	}
}

func TestAuthorize_InvalidRequest_RedirectsWithError(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(url.Values)
		want   string
	}{
		{"response_type is not code", func(p url.Values) { p.Set("response_type", "token") }, "unsupported_response_type"},
		{"scope lacks openid", func(p url.Values) { p.Set("scope", "email profile") }, "invalid_scope"},
		{"code_challenge is missing", func(p url.Values) { p.Del("code_challenge") }, "invalid_request"},
		{"code_challenge_method is plain", func(p url.Values) { p.Set("code_challenge_method", "plain") }, "invalid_request"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)
			params := authorizeParams()
			tc.mutate(params)

			q := redirectQuery(t, s.do(getRequest("/authorize?"+params.Encode())))
			if q.Get("error") != tc.want || q.Get("state") != testState || q.Has("code") {
				t.Errorf("%s: redirect query = %v, want error %q with state and no code", tc.name, q, tc.want)
			}
		})
	}
}

func TestAuthorize_Cancel_RedirectsWithAccessDenied(t *testing.T) {
	s := newTestServer(t)
	form := authorizeParams()
	form.Set("action", "cancel")

	q := redirectQuery(t, s.do(postForm("/authorize", form)))
	if q.Get("error") != "access_denied" || q.Get("state") != testState || q.Has("code") {
		t.Errorf("redirect query = %v, want error access_denied with state and no code", q)
	}
}

func TestAuthorize_LoginWithEmptyEmail_Returns400(t *testing.T) {
	s := newTestServer(t)

	rec := s.do(postForm("/authorize", loginForm("", "Alice", true)))
	if rec.Code != http.StatusBadRequest || rec.Header().Get("Location") != "" {
		t.Errorf("status = %d, Location = %q, want 400 and no redirect", rec.Code, rec.Header().Get("Location"))
	}
}

func TestAuthorize_LoginWithEmptyEmail_KeepsEmailVerifiedChoice(t *testing.T) {
	cases := []struct {
		emailVerified bool
		want          string
	}{
		{true, `name="email_verified" checked>`},
		{false, `name="email_verified">`},
	}

	for _, tc := range cases {
		s := newTestServer(t)

		rec := s.do(postForm("/authorize", loginForm("", "Alice", tc.emailVerified)))
		if !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("email_verified %v: re-rendered form does not contain %q", tc.emailVerified, tc.want)
		}
	}
}

func TestToken_ValidCodeAndVerifier_ReturnsIDTokenWithEnteredClaims(t *testing.T) {
	s := newTestServer(t)
	code := s.login(t, loginForm("Alice@Example.com", "Alice", true))

	rec := s.do(tokenRequest(tokenForm(code, testVerifier)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}

	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}

	res := decodeToken(t, rec)
	if res.AccessToken == "" || res.TokenType != "Bearer" {
		t.Errorf("access_token = %q, token_type = %q, want a token of type Bearer", res.AccessToken, res.TokenType)
	}

	claims := idTokenClaims(t, res.IDToken)
	now := s.clock.now
	want := map[string]any{
		"iss":            testIssuer,
		"aud":            testClientID,
		"sub":            idp.Subject("Alice@Example.com"),
		"nonce":          testNonce,
		"email":          "Alice@Example.com",
		"email_verified": true,
		"name":           "Alice",
		"iat":            float64(now.Unix()),
		"exp":            float64(now.Add(idp.IDTokenTTL).Unix()),
	}

	for k, v := range want {
		if claims[k] != v {
			t.Errorf("claim %s = %v, want %v", k, claims[k], v)
		}
	}
}

func TestToken_FreshLoginRequested_ReturnsAuthTimeOfLogin(t *testing.T) {
	s := newTestServer(t)
	loginAt := s.clock.now
	params := authorizeParams()
	params.Set("prompt", "login")
	params.Set("max_age", "0")

	rec := s.do(getRequest("/authorize?" + params.Encode()))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `name="email"`) {
		t.Fatalf("status = %d, want 200 with the login form; body: %s", rec.Code, rec.Body)
	}

	code := s.login(t, loginForm("alice@example.com", "Alice", true))
	s.clock.now = loginAt.Add(idp.CodeTTL - time.Second)

	claims := idTokenClaims(t, decodeToken(t, s.do(tokenRequest(tokenForm(code, testVerifier)))).IDToken)
	if want := float64(loginAt.Unix()); claims["auth_time"] != want {
		t.Errorf("auth_time = %v, want the login time %v", claims["auth_time"], want)
	}
}

func TestToken_EmailVerifiedUncheckedAndNameEmpty_ReturnsFalseAndOmitsName(t *testing.T) {
	s := newTestServer(t)
	code := s.login(t, loginForm("alice@example.com", "", false))

	claims := idTokenClaims(t, decodeToken(t, s.do(tokenRequest(tokenForm(code, testVerifier)))).IDToken)
	if claims["email_verified"] != false {
		t.Errorf("email_verified = %v, want false", claims["email_verified"])
	}

	if _, ok := claims["name"]; ok {
		t.Errorf("name = %v, want the claim to be absent", claims["name"])
	}
}

func TestToken_ClientSecretPost_IsAccepted(t *testing.T) {
	s := newTestServer(t)
	code := s.login(t, loginForm("alice@example.com", "Alice", true))

	form := tokenForm(code, testVerifier)
	form.Set("client_id", testClientID)
	form.Set("client_secret", testClientSecret)

	if rec := s.do(postForm("/token", form)); rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}
}

func TestToken_InvalidClient_Returns401(t *testing.T) {
	s := newTestServer(t)
	code := s.login(t, loginForm("alice@example.com", "Alice", true))

	req := postForm("/token", tokenForm(code, testVerifier))
	req.SetBasicAuth(testClientID, "wrong")

	rec := s.do(req)
	if rec.Code != http.StatusUnauthorized || decodeToken(t, rec).Error != "invalid_client" {
		t.Errorf("status = %d, body = %s, want 401 invalid_client", rec.Code, rec.Body)
	}
}

func TestToken_InvalidGrant_Returns400(t *testing.T) {
	cases := []struct {
		name string
		// prepare logs in, may change state, and returns the token request form.
		prepare func(t *testing.T, s *testServer) url.Values
	}{
		{"wrong code_verifier", func(t *testing.T, s *testServer) url.Values {
			t.Helper()

			return tokenForm(s.login(t, loginForm("a@example.com", "A", true)), testVerifier+"x")
		}},
		{"unknown code", func(_ *testing.T, _ *testServer) url.Values {
			return tokenForm("unknown", testVerifier)
		}},
		{"redirect_uri differs from the authorization request", func(t *testing.T, s *testServer) url.Values {
			t.Helper()

			form := tokenForm(s.login(t, loginForm("a@example.com", "A", true)), testVerifier)
			form.Set("redirect_uri", "http://localhost:5173/sso/callback")

			return form
		}},
		{"code already used", func(t *testing.T, s *testServer) url.Values {
			t.Helper()

			form := tokenForm(s.login(t, loginForm("a@example.com", "A", true)), testVerifier)
			if rec := s.do(tokenRequest(form)); rec.Code != http.StatusOK {
				t.Fatalf("first exchange: status = %d, want 200", rec.Code)
			}

			return form
		}},
		{"code used once with a wrong verifier", func(t *testing.T, s *testServer) url.Values {
			t.Helper()

			code := s.login(t, loginForm("a@example.com", "A", true))
			if rec := s.do(tokenRequest(tokenForm(code, "wrong"))); rec.Code != http.StatusBadRequest {
				t.Fatalf("first exchange: status = %d, want 400", rec.Code)
			}

			return tokenForm(code, testVerifier)
		}},
		{"code expired exactly at its TTL", func(t *testing.T, s *testServer) url.Values {
			t.Helper()

			form := tokenForm(s.login(t, loginForm("a@example.com", "A", true)), testVerifier)
			s.clock.now = s.clock.now.Add(idp.CodeTTL)

			return form
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)

			rec := s.do(tokenRequest(tc.prepare(t, s)))
			if rec.Code != http.StatusBadRequest || decodeToken(t, rec).Error != "invalid_grant" {
				t.Errorf("%s: status = %d, body = %s, want 400 invalid_grant", tc.name, rec.Code, rec.Body)
			}
		})
	}
}

func TestToken_CodeJustBeforeTTL_IsAccepted(t *testing.T) {
	s := newTestServer(t)
	form := tokenForm(s.login(t, loginForm("a@example.com", "A", true)), testVerifier)
	s.clock.now = s.clock.now.Add(idp.CodeTTL - time.Second)

	if rec := s.do(tokenRequest(form)); rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200; body: %s", rec.Code, rec.Body)
	}
}

func TestToken_UnsupportedGrantType_Returns400(t *testing.T) {
	s := newTestServer(t)
	form := tokenForm("any", testVerifier)
	form.Set("grant_type", "client_credentials")

	rec := s.do(tokenRequest(form))
	if rec.Code != http.StatusBadRequest || decodeToken(t, rec).Error != "unsupported_grant_type" {
		t.Errorf("status = %d, body = %s, want 400 unsupported_grant_type", rec.Code, rec.Body)
	}
}
