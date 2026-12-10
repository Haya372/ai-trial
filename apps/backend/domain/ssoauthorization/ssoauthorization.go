package ssoauthorization

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/securetoken"
)

// ExpiryDuration is how long an authorization request stays usable (SPEC-012).
const ExpiryDuration = 10 * time.Minute

// codeVerifierPattern is the code_verifier syntax of RFC 7636 section 4.1:
// 43 to 128 unreserved characters.
var codeVerifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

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
	Purpose() Purpose
	// UserID returns the user whose session created the request, or false
	// unless Purpose is PurposeReauth.
	UserID() (uuid.UUID, bool)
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
	purpose      Purpose
	userID       uuid.UUID // uuid.Nil unless purpose is PurposeReauth
	expiresAt    time.Time
	createdAt    time.Time
}

// Issue creates a login request for provider that expires ExpiryDuration after
// now, generating its state and nonce. The caller generates codeVerifier with the
// OAuth library (ADR-043), so this package does not depend on it. The
// plaintext State is returned separately because it is never stored.
func Issue(provider, codeVerifier string, now time.Time) (SSOAuthorization, State, error) {
	return issue(provider, codeVerifier, PurposeLogin, uuid.Nil, now)
}

// IssueForReauth is Issue for confirming the identity of userID, the user of
// the session that starts the request (SPEC-014).
func IssueForReauth(
	provider, codeVerifier string, userID uuid.UUID, now time.Time,
) (SSOAuthorization, State, error) {
	if userID == uuid.Nil {
		return nil, State{}, fmt.Errorf("%w: nil user_id", errInvalidInput)
	}
	return issue(provider, codeVerifier, PurposeReauth, userID, now)
}

func issue(
	provider, codeVerifier string, purpose Purpose, userID uuid.UUID, now time.Time,
) (SSOAuthorization, State, error) {
	if provider == "" {
		return nil, State{}, fmt.Errorf("%w: empty provider", errInvalidInput)
	}
	if !codeVerifierPattern.MatchString(codeVerifier) {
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
		purpose:      purpose,
		userID:       userID,
		expiresAt:    now.Add(ExpiryDuration),
		createdAt:    now,
	}, state, nil
}

type RestoreParams struct {
	StateHash    StateHash
	Provider     string
	CodeVerifier string
	Nonce        string
	Purpose      Purpose
	UserID       *uuid.UUID
	ExpiresAt    time.Time
	CreatedAt    time.Time
}

// Restore rebuilds a request read from storage and rejects one that breaks the
// aggregate's invariants. The error names none of the secret fields.
func Restore(p RestoreParams) (SSOAuthorization, error) {
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf("%w: expires_at not after created_at", errBrokenInvariant)
	}
	var userID uuid.UUID
	switch p.Purpose {
	case PurposeLogin:
		if p.UserID != nil {
			return nil, fmt.Errorf("%w: login request with user_id", errBrokenInvariant)
		}
	case PurposeReauth:
		if p.UserID == nil || *p.UserID == uuid.Nil {
			return nil, fmt.Errorf("%w: reauth request without user_id", errBrokenInvariant)
		}
		userID = *p.UserID
	default:
		return nil, fmt.Errorf("%w: unknown purpose %q", errBrokenInvariant, p.Purpose)
	}
	return &ssoAuthorizationEntity{
		stateHash:    p.StateHash,
		provider:     p.Provider,
		codeVerifier: p.CodeVerifier,
		nonce:        p.Nonce,
		purpose:      p.Purpose,
		userID:       userID,
		expiresAt:    p.ExpiresAt,
		createdAt:    p.CreatedAt,
	}, nil
}

func (a *ssoAuthorizationEntity) StateHash() StateHash { return a.stateHash }
func (a *ssoAuthorizationEntity) Provider() string     { return a.provider }
func (a *ssoAuthorizationEntity) CodeVerifier() string { return a.codeVerifier }
func (a *ssoAuthorizationEntity) Nonce() string        { return a.nonce }
func (a *ssoAuthorizationEntity) Purpose() Purpose     { return a.purpose }
func (a *ssoAuthorizationEntity) ExpiresAt() time.Time { return a.expiresAt }
func (a *ssoAuthorizationEntity) CreatedAt() time.Time { return a.createdAt }

func (a *ssoAuthorizationEntity) UserID() (uuid.UUID, bool) {
	return a.userID, a.purpose == PurposeReauth
}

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
