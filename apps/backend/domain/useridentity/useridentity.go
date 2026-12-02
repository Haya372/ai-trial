package useridentity

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

var errInvalidInput = errors.New("invalid user identity input")

// UserIdentity is one IdP account linked to an account. Accounts are found by
// Provider and Subject, not by e-mail, so a link survives an e-mail change at
// the IdP (ADR-043). It is a separate aggregate from User.
type UserIdentity interface {
	ID() uuid.UUID
	UserID() uuid.UUID
	Provider() string
	// Subject is the account ID at the IdP (the ID token's sub claim).
	Subject() string
	CreatedAt() time.Time
}

type userIdentityEntity struct {
	id        uuid.UUID
	userID    uuid.UUID
	provider  string
	subject   string
	createdAt time.Time
}

// New links the IdP account (provider, subject) to userID at now.
func New(userID uuid.UUID, provider, subject string, now time.Time) (UserIdentity, error) {
	if provider == "" || subject == "" {
		return nil, fmt.Errorf("%w: empty provider or subject", errInvalidInput)
	}
	return &userIdentityEntity{
		id:        uuid.New(),
		userID:    userID,
		provider:  provider,
		subject:   subject,
		createdAt: now,
	}, nil
}

type RestoreParams struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Provider  string
	Subject   string
	CreatedAt time.Time
}

// Restore rebuilds an identity read from storage. Its invariants are
// uniqueness constraints that the database enforces.
func Restore(p RestoreParams) UserIdentity {
	return &userIdentityEntity{
		id:        p.ID,
		userID:    p.UserID,
		provider:  p.Provider,
		subject:   p.Subject,
		createdAt: p.CreatedAt,
	}
}

func (i *userIdentityEntity) ID() uuid.UUID        { return i.id }
func (i *userIdentityEntity) UserID() uuid.UUID    { return i.userID }
func (i *userIdentityEntity) Provider() string     { return i.provider }
func (i *userIdentityEntity) Subject() string      { return i.subject }
func (i *userIdentityEntity) CreatedAt() time.Time { return i.createdAt }
