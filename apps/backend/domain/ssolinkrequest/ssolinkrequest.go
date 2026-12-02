package ssolinkrequest

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

// ExpiryDuration is how long a link request stays usable (SPEC-012).
const ExpiryDuration = 10 * time.Minute

var (
	errInvalidInput    = errors.New("invalid sso link request input")
	errBrokenInvariant = errors.New("sso link request invariant broken")
)

// SSOLinkRequest holds an IdP account waiting to be linked to an existing
// account until the user confirms with the account's password. It is a
// separate aggregate from User.
type SSOLinkRequest interface {
	TokenHash() TokenHash
	UserID() uuid.UUID
	Provider() string
	Subject() string
	// Email is the account's address when the request was created, shown on
	// the link page.
	Email() user.Email
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
}

type ssoLinkRequestEntity struct {
	tokenHash TokenHash
	userID    uuid.UUID
	provider  string
	subject   string
	email     user.Email
	expiresAt time.Time
	createdAt time.Time
}

type IssueParams struct {
	UserID   uuid.UUID
	Provider string
	Subject  string
	Email    user.Email
}

// Issue creates a request that expires ExpiryDuration after now. The plaintext
// Token is returned separately because it is never stored.
func Issue(p IssueParams, now time.Time) (SSOLinkRequest, Token, error) {
	if p.Provider == "" || p.Subject == "" {
		return nil, Token{}, fmt.Errorf("%w: empty provider or subject", errInvalidInput)
	}
	token, err := GenerateToken()
	if err != nil {
		return nil, Token{}, err
	}
	return &ssoLinkRequestEntity{
		tokenHash: token.Hash(),
		userID:    p.UserID,
		provider:  p.Provider,
		subject:   p.Subject,
		email:     p.Email,
		expiresAt: now.Add(ExpiryDuration),
		createdAt: now,
	}, token, nil
}

type RestoreParams struct {
	TokenHash TokenHash
	UserID    uuid.UUID
	Provider  string
	Subject   string
	Email     user.Email
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Restore rebuilds a request read from storage and rejects one that breaks the
// aggregate's invariants. The error names only the user ID, never the token
// hash.
func Restore(p RestoreParams) (SSOLinkRequest, error) {
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf("%w: expires_at not after created_at (user %s)", errBrokenInvariant, p.UserID)
	}
	return &ssoLinkRequestEntity{
		tokenHash: p.TokenHash,
		userID:    p.UserID,
		provider:  p.Provider,
		subject:   p.Subject,
		email:     p.Email,
		expiresAt: p.ExpiresAt,
		createdAt: p.CreatedAt,
	}, nil
}

func (r *ssoLinkRequestEntity) TokenHash() TokenHash { return r.tokenHash }
func (r *ssoLinkRequestEntity) UserID() uuid.UUID    { return r.userID }
func (r *ssoLinkRequestEntity) Provider() string     { return r.provider }
func (r *ssoLinkRequestEntity) Subject() string      { return r.subject }
func (r *ssoLinkRequestEntity) Email() user.Email    { return r.email }
func (r *ssoLinkRequestEntity) ExpiresAt() time.Time { return r.expiresAt }
func (r *ssoLinkRequestEntity) CreatedAt() time.Time { return r.createdAt }

func (r *ssoLinkRequestEntity) IsExpired(now time.Time) bool {
	return !now.Before(r.expiresAt)
}
