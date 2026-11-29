package user

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const maxStoredFailedLoginCount = 4

var errBrokenInvariant = errors.New("user invariant broken")

type User interface {
	ID() uuid.UUID
	Email() Email
	DisplayName() string
	ComparePassword(password LoginPassword) error
	PasswordHash() string
	FailedLoginCount() int
	LockedUntil() *time.Time
}

type userEntity struct {
	id               uuid.UUID
	email            Email
	displayName      string
	passwordHash     string
	failedLoginCount int
	lockedUntil      *time.Time
}

func New(id uuid.UUID, email Email, displayName, passwordHash string) User {
	return &userEntity{id: id, email: email, displayName: displayName, passwordHash: passwordHash}
}

type RestoreParams struct {
	ID               uuid.UUID
	Email            Email
	DisplayName      string
	PasswordHash     string
	FailedLoginCount int
	LockedUntil      *time.Time
}

// Restore rebuilds a stored user and rejects one that breaks the aggregate's
// invariants.
func Restore(p RestoreParams) (User, error) {
	if p.FailedLoginCount < 0 || p.FailedLoginCount > maxStoredFailedLoginCount {
		return nil, fmt.Errorf("%w: failed login count %d out of range (id %s)",
			errBrokenInvariant, p.FailedLoginCount, p.ID)
	}
	return &userEntity{
		id:               p.ID,
		email:            p.Email,
		displayName:      p.DisplayName,
		passwordHash:     p.PasswordHash,
		failedLoginCount: p.FailedLoginCount,
		lockedUntil:      copyTime(p.LockedUntil),
	}, nil
}

func (u *userEntity) ID() uuid.UUID           { return u.id }
func (u *userEntity) Email() Email            { return u.email }
func (u *userEntity) DisplayName() string     { return u.displayName }
func (u *userEntity) PasswordHash() string    { return u.passwordHash }
func (u *userEntity) FailedLoginCount() int   { return u.failedLoginCount }
func (u *userEntity) LockedUntil() *time.Time { return copyTime(u.lockedUntil) }

func (u *userEntity) ComparePassword(password LoginPassword) error {
	return compareHash(u.passwordHash, password.plain)
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}
