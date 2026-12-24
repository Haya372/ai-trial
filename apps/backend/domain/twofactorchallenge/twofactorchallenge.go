package twofactorchallenge

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ExpiryDuration is how long the second step of a login stays usable
// (SPEC-016).
const ExpiryDuration = 5 * time.Minute

var errBrokenInvariant = errors.New("two-factor challenge invariant broken")

// TwoFactorChallenge is the wait for the second step of a login, issued when
// the password matched for a user with two-factor authentication enabled
// (SPEC-016). It is a separate aggregate from User and holds only the hash of
// the plaintext token.
type TwoFactorChallenge interface {
	TokenHash() TokenHash
	UserID() uuid.UUID
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
}

type challengeEntity struct {
	tokenHash TokenHash
	userID    uuid.UUID
	expiresAt time.Time
	createdAt time.Time
}

// Issue creates a challenge for userID that expires ExpiryDuration after now.
// The plaintext Token is returned separately because it is handed out only
// once (in the cookie) and never stored.
func Issue(userID uuid.UUID, now time.Time) (TwoFactorChallenge, Token, error) {
	token, err := GenerateToken()
	if err != nil {
		return nil, Token{}, err
	}
	return &challengeEntity{
		tokenHash: token.Hash(),
		userID:    userID,
		expiresAt: now.Add(ExpiryDuration),
		createdAt: now,
	}, token, nil
}

type RestoreParams struct {
	TokenHash TokenHash
	UserID    uuid.UUID
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Restore rebuilds a challenge read from storage and rejects one that breaks
// the aggregate's invariants. The error names only the user ID, never the
// token hash.
func Restore(p RestoreParams) (TwoFactorChallenge, error) {
	if p.TokenHash.String() == "" {
		return nil, fmt.Errorf("%w: empty token hash (user %s)", errBrokenInvariant, p.UserID)
	}
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf(
			"%w: expires_at not after created_at (user %s)",
			errBrokenInvariant,
			p.UserID,
		)
	}
	return &challengeEntity{
		tokenHash: p.TokenHash,
		userID:    p.UserID,
		expiresAt: p.ExpiresAt,
		createdAt: p.CreatedAt,
	}, nil
}

func (c *challengeEntity) TokenHash() TokenHash { return c.tokenHash }
func (c *challengeEntity) UserID() uuid.UUID    { return c.userID }
func (c *challengeEntity) ExpiresAt() time.Time { return c.expiresAt }
func (c *challengeEntity) CreatedAt() time.Time { return c.createdAt }

func (c *challengeEntity) IsExpired(now time.Time) bool {
	return !now.Before(c.expiresAt)
}
