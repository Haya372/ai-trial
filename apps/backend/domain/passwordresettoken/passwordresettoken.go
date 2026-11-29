package passwordresettoken

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// ExpiryDuration is how long an issued token stays usable (SPEC-011).
const ExpiryDuration = 30 * time.Minute

var errBrokenInvariant = errors.New("password reset token invariant broken")

// PasswordResetToken is a one-time token for resetting a user's password. It is
// a separate aggregate from User and holds only the hash of the plaintext token.
type PasswordResetToken interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	TokenHash() TokenHash
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
}

type passwordResetTokenEntity struct {
	id        uuid.UUID
	userID    uuid.UUID
	tokenHash TokenHash
	expiresAt time.Time
	createdAt time.Time
}

// Issue creates a new token for userID that expires ExpiryDuration after now.
// The plaintext Token is returned separately because it is handed out only
// once (in the reset link) and never stored.
func Issue(userID uuid.UUID, now time.Time) (PasswordResetToken, Token, error) {
	token, err := GenerateToken()
	if err != nil {
		return nil, Token{}, err
	}
	return &passwordResetTokenEntity{
		id:        uuid.New(),
		userID:    userID,
		tokenHash: token.Hash(),
		expiresAt: now.Add(ExpiryDuration),
		createdAt: now,
	}, token, nil
}

type RestoreParams struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash TokenHash
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Restore rebuilds a token read from storage and rejects one that breaks the
// aggregate's invariants. The error names only the ID, never the token hash.
func Restore(p RestoreParams) (PasswordResetToken, error) {
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf("%w: expires_at not after created_at (id %s)", errBrokenInvariant, p.ID)
	}
	return &passwordResetTokenEntity{
		id:        p.ID,
		userID:    p.UserID,
		tokenHash: p.TokenHash,
		expiresAt: p.ExpiresAt,
		createdAt: p.CreatedAt,
	}, nil
}

func (t *passwordResetTokenEntity) ID() uuid.UUID        { return t.id }
func (t *passwordResetTokenEntity) UserID() uuid.UUID    { return t.userID }
func (t *passwordResetTokenEntity) TokenHash() TokenHash { return t.tokenHash }
func (t *passwordResetTokenEntity) ExpiresAt() time.Time { return t.expiresAt }
func (t *passwordResetTokenEntity) CreatedAt() time.Time { return t.createdAt }

func (t *passwordResetTokenEntity) IsExpired(now time.Time) bool {
	return !now.Before(t.expiresAt)
}
