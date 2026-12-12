package idp_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/infrastructure/idp"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

var loginURL = sso.AuthorizationURLOptions{}

const (
	testClientID     = "ai-trial"
	testClientSecret = "test-secret"
	testRedirectURI  = "http://localhost:5173/sso/callback"
	testCode         = "test-authorization-code"
	testNonce        = "test-nonce-value"
	testSubject      = "subject-123"
	testEmail        = "Alice@example.com"
	testName         = "Alice"
	responseTypeCode = "code"
	// Short enough to keep the timeout tests fast, long enough for a local
	// httptest round trip.
	testTimeout = 300 * time.Millisecond
	// Longer than testTimeout, so a request to a stalled endpoint only
	// finishes in time if the client timeout cuts it.
	stallDuration = 3 * time.Second
)

var testVerifier = oauth2.GenerateVerifier()

type signingKey struct {
	kid string
	key *rsa.PrivateKey
}

func newSigningKey(t *testing.T, kid string) signingKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return signingKey{kid: kid, key: key}
}

// testIdP is an OIDC provider on httptest. Fields guarded by mu can be
// changed by a test between calls to simulate IdP failures and key rotation.
type testIdP struct {
	t   *testing.T
	srv *httptest.Server

	mu              sync.Mutex
	published       []signingKey
	signer          signingKey
	claims          map[string]any
	omitIDToken     bool
	tokenStatus     int
	discoveryStatus int
	discoveryStall  bool
	tokenStall      bool
	jwksStall       bool
	discoveryHits   int
	jwksHits        int
	tokenHits       int
	tokenForm       url.Values
}

func newTestIdP(t *testing.T) *testIdP {
	t.Helper()
	key := newSigningKey(t, "key-1")
	p := &testIdP{t: t, published: []signingKey{key}, signer: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("/jwks", p.jwks)
	mux.HandleFunc("/token", p.token)
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	p.claims = map[string]any{
		"iss":            p.srv.URL,
		"aud":            testClientID,
		"sub":            testSubject,
		"email":          testEmail,
		"email_verified": true,
		"name":           testName,
		"nonce":          testNonce,
		"iat":            time.Now().Unix(),
		"exp":            time.Now().Add(time.Hour).Unix(),
	}
	return p
}

func (p *testIdP) issuer() string { return p.srv.URL }

func (p *testIdP) config() idp.Config {
	return idp.Config{
		Issuer:       p.issuer(),
		ClientID:     testClientID,
		ClientSecret: testClientSecret,
		RedirectURI:  testRedirectURI,
	}
}

func (p *testIdP) newProvider() *idp.OIDCProvider {
	return idp.NewOIDCProvider(p.config(), &http.Client{Timeout: testTimeout})
}

func (p *testIdP) set(f func(p *testIdP)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(p)
}

func (p *testIdP) counts() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.discoveryHits, p.jwksHits
}

// stall blocks until the client gives up, or stallDuration passes so that a
// client without a timeout still fails the test instead of hanging.
func stall(r *http.Request) {
	select {
	case <-r.Context().Done():
	case <-time.After(stallDuration):
	}
}

func (p *testIdP) discovery(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.discoveryHits++
	status, stalled := p.discoveryStatus, p.discoveryStall
	p.mu.Unlock()
	if stalled {
		stall(r)
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, map[string]any{
		"issuer":                                p.issuer(),
		"authorization_endpoint":                p.issuer() + "/authorize",
		"token_endpoint":                        p.issuer() + "/token",
		"jwks_uri":                              p.issuer() + "/jwks",
		"response_types_supported":              []string{responseTypeCode},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	})
}

func (p *testIdP) jwks(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.jwksHits++
	stalled := p.jwksStall
	keys := make([]jose.JSONWebKey, 0, len(p.published))
	for _, k := range p.published {
		keys = append(keys, jose.JSONWebKey{Key: &k.key.PublicKey, KeyID: k.kid, Algorithm: "RS256", Use: "sig"})
	}
	p.mu.Unlock()
	if stalled {
		stall(r)
		return
	}
	writeJSON(w, jose.JSONWebKeySet{Keys: keys})
}

func (p *testIdP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	// client_secret_basic only, the OIDC default. An oauth2 client that
	// probes auth styles would send the code again after this 401.
	if id, secret, ok := r.BasicAuth(); !ok || id != testClientID || secret != testClientSecret {
		p.mu.Lock()
		p.tokenHits++
		p.mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		writeJSON(w, map[string]any{"error": "invalid_client"})
		return
	}
	p.mu.Lock()
	p.tokenHits++
	p.tokenForm = r.PostForm
	status, stalled, omit := p.tokenStatus, p.tokenStall, p.omitIDToken
	signer, claims := p.signer, maps.Clone(p.claims)
	p.mu.Unlock()
	if stalled {
		stall(r)
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		writeJSON(w, map[string]any{"error": "invalid_grant"})
		return
	}
	resp := map[string]any{"access_token": "access-token", "token_type": "Bearer", "expires_in": 3600}
	if !omit {
		resp["id_token"] = p.sign(signer, claims)
	}
	writeJSON(w, resp)
}

func (p *testIdP) sign(k signingKey, claims map[string]any) string {
	p.t.Helper()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: k.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", k.kid),
	)
	if err != nil {
		p.t.Errorf("new signer: %v", err)
		return ""
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		p.t.Errorf("marshal claims: %v", err)
		return ""
	}
	jws, err := signer.Sign(payload)
	if err != nil {
		p.t.Errorf("sign: %v", err)
		return ""
	}
	s, err := jws.CompactSerialize()
	if err != nil {
		p.t.Errorf("serialize: %v", err)
	}
	return s
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func TestNewOIDCProvider_doesNotContactIdP(t *testing.T) {
	p := newTestIdP(t)

	p.newProvider()

	if discovery, jwks := p.counts(); discovery != 0 || jwks != 0 {
		t.Errorf("requests after NewOIDCProvider: discovery=%d jwks=%d, want 0", discovery, jwks)
	}
}

func TestOIDCProvider_BuildAuthorizationURL(t *testing.T) {
	p := newTestIdP(t)
	state := ssoauthorization.NewState("test-state")

	raw, err := p.newProvider().BuildAuthorizationURL(t.Context(), state, testNonce, testVerifier, loginURL)
	if err != nil {
		t.Fatalf("BuildAuthorizationURL error = %v", err)
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse %q: %v", raw, err)
	}
	if got, want := u.Scheme+"://"+u.Host+u.Path, p.issuer()+"/authorize"; got != want {
		t.Errorf("endpoint = %q, want %q", got, want)
	}
	sum := sha256.Sum256([]byte(testVerifier))
	want := map[string]string{
		"response_type":         responseTypeCode,
		"client_id":             testClientID,
		"redirect_uri":          testRedirectURI,
		"scope":                 "openid email profile",
		"state":                 "test-state",
		"nonce":                 testNonce,
		"code_challenge":        base64.RawURLEncoding.EncodeToString(sum[:]),
		"code_challenge_method": "S256",
	}
	q := u.Query()
	for k, v := range want {
		if got := q.Get(k); got != v {
			t.Errorf("query %s = %q, want %q", k, got, v)
		}
	}
	if q.Has("code_verifier") {
		t.Error("authorization URL must not carry code_verifier")
	}
}

func TestOIDCProvider_discoversOnceAndSharesTheResult(t *testing.T) {
	p := newTestIdP(t)
	provider := p.newProvider()
	state := ssoauthorization.NewState("test-state")

	for range 2 {
		if _, err := provider.BuildAuthorizationURL(t.Context(), state, testNonce, testVerifier, loginURL); err != nil {
			t.Fatalf("BuildAuthorizationURL error = %v", err)
		}
		if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err != nil {
			t.Fatalf("ExchangeCode error = %v", err)
		}
	}

	if discovery, jwks := p.counts(); discovery != 1 || jwks != 1 {
		t.Errorf("requests: discovery=%d jwks=%d, want 1 each", discovery, jwks)
	}
}

func TestOIDCProvider_retriesDiscoveryAfterFailure(t *testing.T) {
	p := newTestIdP(t)
	p.set(func(p *testIdP) { p.discoveryStatus = http.StatusServiceUnavailable })
	provider := p.newProvider()
	state := ssoauthorization.NewState("test-state")

	if _, err := provider.BuildAuthorizationURL(t.Context(), state, testNonce, testVerifier, loginURL); err == nil {
		t.Fatal("BuildAuthorizationURL error = nil while discovery fails")
	}
	if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err == nil {
		t.Fatal("ExchangeCode error = nil while discovery fails")
	}

	p.set(func(p *testIdP) { p.discoveryStatus = 0 })

	if _, err := provider.BuildAuthorizationURL(t.Context(), state, testNonce, testVerifier, loginURL); err != nil {
		t.Errorf("BuildAuthorizationURL error = %v after the IdP recovered", err)
	}
	if discovery, _ := p.counts(); discovery != 3 {
		t.Errorf("discovery requests = %d, want 3", discovery)
	}
}

func TestOIDCProvider_ExchangeCode_returnsClaims(t *testing.T) {
	p := newTestIdP(t)

	got, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
	if err != nil {
		t.Fatalf("ExchangeCode error = %v", err)
	}

	want := sso.IdPClaims{Subject: testSubject, Email: testEmail, EmailVerified: true, Name: testName}
	if got != want {
		t.Errorf("ExchangeCode() = %+v, want %+v", got, want)
	}
	p.mu.Lock()
	form := p.tokenForm
	p.mu.Unlock()
	wantForm := map[string]string{
		"grant_type":    "authorization_code",
		"code":          testCode,
		"code_verifier": testVerifier,
		"redirect_uri":  testRedirectURI,
	}
	for k, v := range wantForm {
		if got := form.Get(k); got != v {
			t.Errorf("token request %s = %q, want %q", k, got, v)
		}
	}
}

func TestOIDCProvider_ExchangeCode_treatsMissingOptionalClaimsAsZero(t *testing.T) {
	p := newTestIdP(t)
	p.set(func(p *testIdP) {
		delete(p.claims, "email_verified")
		delete(p.claims, "name")
	})

	got, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
	if err != nil {
		t.Fatalf("ExchangeCode error = %v", err)
	}

	want := sso.IdPClaims{Subject: testSubject, Email: testEmail}
	if got != want {
		t.Errorf("ExchangeCode() = %+v, want %+v", got, want)
	}
}

func TestOIDCProvider_ExchangeCode_rejectsInvalidResponses(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, p *testIdP)
	}{
		{"different issuer", func(_ *testing.T, p *testIdP) { p.claims["iss"] = "https://evil.example.com" }},
		{"different audience", func(_ *testing.T, p *testIdP) { p.claims["aud"] = "other-client" }},
		{"expired", func(_ *testing.T, p *testIdP) { p.claims["exp"] = time.Now().Add(-time.Minute).Unix() }},
		{"different nonce", func(_ *testing.T, p *testIdP) { p.claims["nonce"] = "other-nonce" }},
		{"no nonce", func(_ *testing.T, p *testIdP) { delete(p.claims, "nonce") }},
		{"signed by an unpublished key", func(t *testing.T, p *testIdP) {
			t.Helper()
			// Same kid as the published key, so only the signature check can
			// reject it.
			p.signer = signingKey{kid: p.signer.kid, key: newSigningKey(t, "unused").key}
		}},
		{"no id_token", func(_ *testing.T, p *testIdP) { p.omitIDToken = true }},
		{"token endpoint error", func(_ *testing.T, p *testIdP) { p.tokenStatus = http.StatusBadRequest }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestIdP(t)
			p.set(func(p *testIdP) { tt.setup(t, p) })

			_, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
			if err == nil {
				t.Fatal("ExchangeCode error = nil, want an error")
			}
			// The port requires these to stay out of errors, which may be
			// logged.
			for _, secret := range []string{testCode, testVerifier, testNonce, testClientSecret} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("error %q contains a secret value %q", err, secret)
				}
			}
		})
	}
}

// The authorization code is single-use. A second redemption after a failure
// can make the IdP revoke tokens it already issued for the code.
func TestOIDCProvider_ExchangeCode_sendsTheCodeOnlyOnceOnFailure(t *testing.T) {
	tests := []struct {
		name string
		fail func(p *testIdP)
	}{
		{"error response", func(p *testIdP) { p.tokenStatus = http.StatusBadRequest }},
		{"timeout", func(p *testIdP) { p.tokenStall = true }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestIdP(t)
			p.set(tt.fail)

			if _, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err == nil {
				t.Fatal("ExchangeCode error = nil, want an error")
			}

			p.mu.Lock()
			hits := p.tokenHits
			p.mu.Unlock()
			if hits != 1 {
				t.Errorf("token requests = %d, want 1", hits)
			}
		})
	}
}

func TestOIDCProvider_timesOutStalledRequests(t *testing.T) {
	tests := []struct {
		name  string
		stall func(p *testIdP)
		call  func(t *testing.T, provider *idp.OIDCProvider) error
	}{
		{
			"discovery",
			func(p *testIdP) { p.discoveryStall = true },
			func(t *testing.T, provider *idp.OIDCProvider) error {
				t.Helper()
				_, err := provider.BuildAuthorizationURL(
					t.Context(), ssoauthorization.NewState("s"), testNonce, testVerifier, loginURL)
				return err
			},
		},
		{
			"token endpoint",
			func(p *testIdP) { p.tokenStall = true },
			func(t *testing.T, provider *idp.OIDCProvider) error {
				t.Helper()
				_, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
				return err
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestIdP(t)
			p.set(tt.stall)

			// t.Context() has no deadline, so only the HTTP client's timeout
			// can end the request.
			start := time.Now()
			err := tt.call(t, p.newProvider())
			elapsed := time.Since(start)

			if err == nil {
				t.Fatal("error = nil, want a timeout")
			}
			if elapsed >= stallDuration {
				t.Errorf("returned after %v, want it cut by the %v client timeout", elapsed, testTimeout)
			}
		})
	}
}

// The use cases bound the IdP round trips by the request context (SPEC-012),
// so a caller must not wait past its deadline behind another caller's
// discovery.
func TestOIDCProvider_waitingForDiscoveryHonorsTheContext(t *testing.T) {
	p := newTestIdP(t)
	p.set(func(p *testIdP) { p.discoveryStall = true })
	provider := p.newProvider()
	state := ssoauthorization.NewState("test-state")

	first := make(chan struct{})
	go func() {
		defer close(first)
		// No deadline, so it holds the lock until the client timeout.
		_, err := provider.BuildAuthorizationURL(context.Background(), state, testNonce, testVerifier, loginURL)
		if err == nil {
			t.Error("first BuildAuthorizationURL error = nil while discovery stalls")
		}
	}()
	t.Cleanup(func() { <-first })
	for {
		if discovery, _ := p.counts(); discovery == 1 {
			break
		}
		time.Sleep(time.Millisecond)
	}

	const deadline = 20 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), deadline)
	defer cancel()
	start := time.Now()
	_, err := provider.BuildAuthorizationURL(ctx, state, testNonce, testVerifier, loginURL)
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed >= testTimeout/2 {
		t.Errorf("returned after %v, want soon after its %v deadline", elapsed, deadline)
	}
}

func TestOIDCProvider_refetchesJWKSForAnUnknownKey(t *testing.T) {
	p := newTestIdP(t)
	provider := p.newProvider()
	if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err != nil {
		t.Fatalf("ExchangeCode error = %v", err)
	}

	rotated := newSigningKey(t, "key-2")
	p.set(func(p *testIdP) {
		p.published = append(p.published, rotated)
		p.signer = rotated
	})

	if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err != nil {
		t.Fatalf("ExchangeCode error = %v after key rotation", err)
	}
	if _, jwks := p.counts(); jwks != 2 {
		t.Errorf("JWKS requests = %d, want 2 (one refetch for the new kid)", jwks)
	}
}

// A stalled JWKS fetch keeps running in the background regardless of the
// caller's context (ADR-043), and later verifications wait for it. The HTTP
// client timeout must end it so the next request can fetch again.
func TestOIDCProvider_recoversFromStalledJWKSFetch(t *testing.T) {
	p := newTestIdP(t)
	p.set(func(p *testIdP) { p.jwksStall = true })
	provider := p.newProvider()

	start := time.Now()
	if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err == nil {
		t.Fatal("ExchangeCode error = nil while JWKS stalls")
	}
	if elapsed := time.Since(start); elapsed >= stallDuration {
		t.Errorf("returned after %v, want it cut by the %v client timeout", elapsed, testTimeout)
	}

	p.set(func(p *testIdP) { p.jwksStall = false })

	if _, err := provider.ExchangeCode(t.Context(), testCode, testVerifier, testNonce); err != nil {
		t.Errorf("ExchangeCode error = %v after JWKS recovered", err)
	}
}

func TestOIDCProvider_BuildAuthorizationURL_asksForFreshLoginOnlyWhenRequired(t *testing.T) {
	tests := []struct {
		name string
		opts sso.AuthorizationURLOptions
		want map[string][]string
	}{
		{"required", sso.AuthorizationURLOptions{RequireFreshLogin: true},
			map[string][]string{"prompt": {"login"}, "max_age": {"0"}}},
		{"not required", loginURL, map[string][]string{"prompt": nil, "max_age": nil}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestIdP(t)

			raw, err := p.newProvider().BuildAuthorizationURL(
				t.Context(), ssoauthorization.NewState("test-state"), testNonce, testVerifier, tt.opts)
			if err != nil {
				t.Fatalf("BuildAuthorizationURL error = %v", err)
			}
			u, err := url.Parse(raw)
			if err != nil {
				t.Fatalf("parse %q: %v", raw, err)
			}
			for k, want := range tt.want {
				if got := u.Query()[k]; !slices.Equal(got, want) {
					t.Errorf("%s: query %s = %q, want %q", tt.name, k, got, want)
				}
			}
		})
	}
}

func TestOIDCProvider_ExchangeCode_returnsAuthTime(t *testing.T) {
	p := newTestIdP(t)
	want := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	p.set(func(p *testIdP) { p.claims["auth_time"] = want.Unix() })

	got, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
	if err != nil {
		t.Fatalf("ExchangeCode error = %v", err)
	}
	if got.AuthTime == nil || !got.AuthTime.Equal(want) {
		t.Errorf("AuthTime = %v, want %v", got.AuthTime, want)
	}
}

func TestOIDCProvider_ExchangeCode_withoutAuthTime_returnsNilAuthTime(t *testing.T) {
	p := newTestIdP(t)

	got, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
	if err != nil {
		t.Fatalf("ExchangeCode error = %v", err)
	}
	if got.AuthTime != nil {
		t.Errorf("AuthTime = %v, want nil", got.AuthTime)
	}
}

// Signing in does not use auth_time, so an unusable one must not fail it
// (SPEC-012).
func TestOIDCProvider_ExchangeCode_unusableAuthTime_returnsNilAuthTime(t *testing.T) {
	for _, value := range []any{"1765447200", nil, true, map[string]any{}, json.RawMessage("1e400")} {
		p := newTestIdP(t)
		p.set(func(p *testIdP) { p.claims["auth_time"] = value })

		got, err := p.newProvider().ExchangeCode(t.Context(), testCode, testVerifier, testNonce)
		if err != nil {
			t.Errorf("auth_time %#v: ExchangeCode error = %v", value, err)
			continue
		}
		want := sso.IdPClaims{Subject: testSubject, Email: testEmail, EmailVerified: true, Name: testName}
		if got != want {
			t.Errorf("auth_time %#v: ExchangeCode() = %+v, want %+v", value, got, want)
		}
	}
}
