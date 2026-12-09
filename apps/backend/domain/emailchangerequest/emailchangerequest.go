package emailchangerequest

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

// ExpiryDuration is how long an issued confirmation link stays usable
// (SPEC-014).
const ExpiryDuration = 24 * time.Hour

var errBrokenInvariant = errors.New("email change request invariant broken")

// EmailChangeRequest is the confirmation link for changing a user's
// registered address. It is a separate aggregate from User and holds only the
// hash of the plaintext token.
type EmailChangeRequest interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	TokenHash() TokenHash
	// NewEmail is personal data: keep it out of logs and traces.
	NewEmail() user.Email
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
}

type emailChangeRequestEntity struct {
	id        uuid.UUID
	userID    uuid.UUID
	tokenHash TokenHash
	newEmail  user.Email
	expiresAt time.Time
	createdAt time.Time
}

// Issue creates a confirmation link for changing userID's address to
// newEmail, expiring ExpiryDuration after now. The plaintext Token is
// returned separately because it is handed out only once (in the
// confirmation link) and never stored.
func Issue(userID uuid.UUID, newEmail string, now time.Time) (EmailChangeRequest, Token, error) {
	email, err := user.NewEmail(strings.TrimSpace(newEmail))
	if err != nil {
		return nil, Token{}, err
	}
	token, err := GenerateToken()
	if err != nil {
		return nil, Token{}, err
	}
	return &emailChangeRequestEntity{
		id:        uuid.New(),
		userID:    userID,
		tokenHash: token.Hash(),
		newEmail:  email,
		expiresAt: now.Add(ExpiryDuration),
		createdAt: now,
	}, token, nil
}

type RestoreParams struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	TokenHash TokenHash
	NewEmail  user.Email
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Restore rebuilds a request read from storage and rejects one that breaks
// the aggregate's invariants. The error names only the ID, never the token
// hash or the address.
func Restore(p RestoreParams) (EmailChangeRequest, error) {
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf("%w: expires_at not after created_at (id %s)", errBrokenInvariant, p.ID)
	}
	// user.ErrInvalidEmail is a DomainError that handlers would answer with
	// 400, so a corrupt stored address is reported without it.
	if _, err := user.NewEmail(string(p.NewEmail)); err != nil {
		return nil, fmt.Errorf("%w: new_email is not a valid address (id %s)", errBrokenInvariant, p.ID)
	}
	return &emailChangeRequestEntity{
		id:        p.ID,
		userID:    p.UserID,
		tokenHash: p.TokenHash,
		newEmail:  p.NewEmail,
		expiresAt: p.ExpiresAt,
		createdAt: p.CreatedAt,
	}, nil
}

func (r *emailChangeRequestEntity) ID() uuid.UUID        { return r.id }
func (r *emailChangeRequestEntity) UserID() uuid.UUID    { return r.userID }
func (r *emailChangeRequestEntity) TokenHash() TokenHash { return r.tokenHash }
func (r *emailChangeRequestEntity) NewEmail() user.Email { return r.newEmail }
func (r *emailChangeRequestEntity) ExpiresAt() time.Time { return r.expiresAt }
func (r *emailChangeRequestEntity) CreatedAt() time.Time { return r.createdAt }

func (r *emailChangeRequestEntity) IsExpired(now time.Time) bool {
	return !now.Before(r.expiresAt)
}
