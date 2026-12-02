package ssoauthorization

import (
	"errors"
	"fmt"
	"time"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
)

// ExpiryDuration is how long an authorization request stays usable (SPEC-012).
const ExpiryDuration = 10 * time.Minute

// RFC 7636 section 4.1 bounds the code_verifier length.
const (
	minCodeVerifierLength = 43
	maxCodeVerifierLength = 128
)

var (
	errInvalidInput    = errors.New("invalid sso authorization input")
	errBrokenInvariant = errors.New("sso authorization invariant broken")
)

// SSOAuthorization is one authorization request sent to an IdP. It is used
// once, when the browser comes back from the IdP, and then deleted.
type SSOAuthorization interface {
	StateHash() StateHash
	Provider() string
	// CodeVerifier is stored as plaintext because it is sent to the IdP when
	// exchanging the code. Do not log it.
	CodeVerifier() string
	// Nonce is stored as plaintext because it is compared with the ID token's
	// nonce claim. Do not log it.
	Nonce() string
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
	// Verify accepts the request only for the IdP it was created for and only
	// before it expires, returning ErrSSOAuthorizationExpired or
	// ErrSSOAuthorizationProviderMismatch otherwise.
	Verify(provider string, now time.Time) error
}

type ssoAuthorizationEntity struct {
	stateHash    StateHash
	provider     string
	codeVerifier string
	nonce        string
	expiresAt    time.Time
	createdAt    time.Time
}

// Issue creates a request for provider that expires ExpiryDuration after now,
// generating its state and nonce. The caller generates codeVerifier with the
// OAuth library (ADR-043), so this package does not depend on it. The
// plaintext State is returned separately because it is never stored.
func Issue(provider, codeVerifier string, now time.Time) (SSOAuthorization, State, error) {
	if provider == "" {
		return nil, State{}, fmt.Errorf("%w: empty provider", errInvalidInput)
	}
	if !isValidCodeVerifier(codeVerifier) {
		// The value itself is a secret, so only its length is reported.
		return nil, State{}, fmt.Errorf("%w: code_verifier of length %d", errInvalidInput, len(codeVerifier))
	}
	state, err := GenerateState()
	if err != nil {
		return nil, State{}, err
	}
	nonce, err := securetoken.Generate()
	if err != nil {
		return nil, State{}, err
	}
	return &ssoAuthorizationEntity{
		stateHash:    state.Hash(),
		provider:     provider,
		codeVerifier: codeVerifier,
		nonce:        nonce,
		expiresAt:    now.Add(ExpiryDuration),
		createdAt:    now,
	}, state, nil
}

func isValidCodeVerifier(v string) bool {
	if len(v) < minCodeVerifierLength || len(v) > maxCodeVerifierLength {
		return false
	}
	for _, c := range v {
		unreserved := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~'
		if !unreserved {
			return false
		}
	}
	return true
}

type RestoreParams struct {
	StateHash    StateHash
	Provider     string
	CodeVerifier string
	Nonce        string
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

// Restore rebuilds a request read from storage and rejects one that breaks the
// aggregate's invariants. The error names none of the secret fields.
func Restore(p RestoreParams) (SSOAuthorization, error) {
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf("%w: expires_at not after created_at", errBrokenInvariant)
	}
	return &ssoAuthorizationEntity{
		stateHash:    p.StateHash,
		provider:     p.Provider,
		codeVerifier: p.CodeVerifier,
		nonce:        p.Nonce,
		expiresAt:    p.ExpiresAt,
		createdAt:    p.CreatedAt,
	}, nil
}

func (a *ssoAuthorizationEntity) StateHash() StateHash { return a.stateHash }
func (a *ssoAuthorizationEntity) Provider() string     { return a.provider }
func (a *ssoAuthorizationEntity) CodeVerifier() string { return a.codeVerifier }
func (a *ssoAuthorizationEntity) Nonce() string        { return a.nonce }
func (a *ssoAuthorizationEntity) ExpiresAt() time.Time { return a.expiresAt }
func (a *ssoAuthorizationEntity) CreatedAt() time.Time { return a.createdAt }

func (a *ssoAuthorizationEntity) IsExpired(now time.Time) bool {
	return !now.Before(a.expiresAt)
}

func (a *ssoAuthorizationEntity) Verify(provider string, now time.Time) error {
	if a.IsExpired(now) {
		return ErrSSOAuthorizationExpired
	}
	if a.provider != provider {
		return ErrSSOAuthorizationProviderMismatch
	}
	return nil
}
