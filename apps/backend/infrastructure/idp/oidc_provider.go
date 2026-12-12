// Package idp implements sso.IdentityProvider for external IdPs (ADR-043).
// golang.org/x/oauth2 and go-oidc stay inside this package.
package idp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/Haya372/ai-trial/backend/domain/ssoauthorization"
	"github.com/Haya372/ai-trial/backend/usecase/sso"
)

// HTTPTimeout bounds every request to an IdP, including the JWKS refetches
// that go-oidc runs in the background (SPEC-012, ADR-043 decision 10).
const HTTPTimeout = 2 * time.Second

var (
	errDiscovery     = errors.New("oidc discovery failed")
	errExchange      = errors.New("oidc code exchange failed")
	errNoIDToken     = errors.New("oidc token response has no id_token")
	errVerifyIDToken = errors.New("oidc id token verification failed")
	errNonceMismatch = errors.New("oidc id token nonce does not match")
)

// Config is what tells one OIDC IdP from another (ADR-043 decision 6).
type Config struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	RedirectURI  string
}

// OIDCProvider is the IdentityProvider for any IdP that follows OIDC. Create
// one per IdP and share it, so the discovery result and the JWKS cache are
// shared too (ADR-043 decision 10).
type OIDCProvider struct {
	cfg    Config
	client *http.Client

	// sem is a lock that a caller can stop waiting for when its context
	// ends. It guards discovered.
	sem        chan struct{}
	discovered *discovered
}

type discovered struct {
	oauth2   oauth2.Config
	verifier *oidc.IDTokenVerifier
}

var _ sso.IdentityProvider = (*OIDCProvider)(nil)

// NewOIDCProvider does not contact the IdP, so the backend starts even when
// the IdP is unreachable (ADR-043 decision 8). client must have a Timeout.
func NewOIDCProvider(cfg Config, client *http.Client) *OIDCProvider {
	return &OIDCProvider{cfg: cfg, client: client, sem: make(chan struct{}, 1)}
}

func (p *OIDCProvider) BuildAuthorizationURL(
	ctx context.Context, state ssoauthorization.State, nonce, codeVerifier string, opts sso.AuthorizationURLOptions,
) (string, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	params := []oauth2.AuthCodeOption{oidc.Nonce(nonce), oauth2.S256ChallengeOption(codeVerifier)}
	if opts.RequireFreshLogin {
		params = append(params,
			oauth2.SetAuthURLParam("prompt", "login"), oauth2.SetAuthURLParam("max_age", "0"))
	}
	return d.oauth2.AuthCodeURL(state.String(), params...), nil
}

func (p *OIDCProvider) ExchangeCode(
	ctx context.Context, code, codeVerifier, expectedNonce string,
) (sso.IdPClaims, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return sso.IdPClaims{}, err
	}
	// The underlying errors are dropped: oauth2.RetrieveError carries the
	// IdP's response body, which the port requires to keep out of errors.
	token, err := d.oauth2.Exchange(oidc.ClientContext(ctx, p.client), code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return sso.IdPClaims{}, errExchange
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return sso.IdPClaims{}, errNoIDToken
	}
	idToken, err := d.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return sso.IdPClaims{}, fmt.Errorf("%w: %w", errVerifyIDToken, err)
	}
	// go-oidc's Verify does not check nonce (ADR-043).
	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(expectedNonce)) != 1 {
		return sso.IdPClaims{}, errNonceMismatch
	}
	//nolint:tagliatelle // OIDC standard claim names
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		// Raw, so that an unusable value does not fail signing in, which
		// does not need it (SPEC-012).
		AuthTime json.RawMessage `json:"auth_time"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return sso.IdPClaims{}, fmt.Errorf("%w: decode claims: %w", errVerifyIDToken, err)
	}
	return sso.IdPClaims{
		Subject:       idToken.Subject,
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
		Name:          claims.Name,
		AuthTime:      parseAuthTime(claims.AuthTime),
	}, nil
}

// parseAuthTime returns nil unless raw is a JSON number.
func parseAuthTime(raw json.RawMessage) *time.Time {
	// A JSON number may have a fraction, which int64 fails to decode.
	var seconds *float64
	if err := json.Unmarshal(raw, &seconds); err != nil || seconds == nil {
		return nil
	}
	t := time.Unix(int64(*seconds), 0)
	return &t
}

// discover keeps only a successful result, so a failure is retried on the
// next request (ADR-043 decision 8). Callers waiting behind another
// caller's discovery give up at their own context's end, so that the IdP
// round trips stay within the request's deadline (SPEC-012).
func (p *OIDCProvider) discover(ctx context.Context) (*discovered, error) {
	select {
	case p.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errDiscovery, ctx.Err())
	}
	defer func() { <-p.sem }()
	if p.discovered != nil {
		return p.discovered, nil
	}
	// go-oidc builds its JWKS fetcher from this client, not from ctx, so the
	// client timeout is what bounds the background refetches.
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, p.client), p.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errDiscovery, err)
	}
	endpoint := provider.Endpoint()
	// Left unset, oauth2 probes auth styles by resending the request, and
	// with it the single-use code, after any failure. client_secret_basic is
	// the OIDC default.
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	p.discovered = &discovered{
		oauth2: oauth2.Config{
			ClientID:     p.cfg.ClientID,
			ClientSecret: p.cfg.ClientSecret,
			RedirectURL:  p.cfg.RedirectURI,
			Endpoint:     endpoint,
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: p.cfg.ClientID}),
	}
	return p.discovered, nil
}
