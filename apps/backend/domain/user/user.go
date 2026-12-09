package user

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const (
	// MaxFailedLoginAttempts is the number of consecutive failures, made
	// while unlocked, that locks the account.
	MaxFailedLoginAttempts = 5
	// LockDuration is fixed: further failures while locked do not extend it.
	LockDuration = 15 * time.Minute

	maxStoredFailedLoginCount = MaxFailedLoginAttempts - 1
)

var errBrokenInvariant = errors.New("user invariant broken")

//nolint:interfacebloat // one accessor per field of the aggregate plus its transitions
type User interface {
	ID() uuid.UUID
	Email() Email
	DisplayName() string
	// HasPassword is false for an account created by SSO that has not set a
	// password yet; such an account cannot log in with a password.
	HasPassword() bool
	ComparePassword(password LoginPassword) error
	// ComparePasswordOnce takes the typed password as is, for the login and
	// the SSO link, and always pays one bcrypt comparison.
	ComparePasswordOnce(plain string) error
	// PasswordHash is empty when HasPassword is false.
	PasswordHash() string
	FailedLoginCount() int
	LockedUntil() *time.Time
	IsLocked(now time.Time) bool
	// RecordLoginFailure reports whether this failure locked the account, so
	// the caller sends the lock notification once per lock.
	RecordLoginFailure(now time.Time) (updated User, locked bool)
	// ClearLoginFailures is for a successful login and for a successful SSO
	// link to an existing account (SPEC-012).
	ClearLoginFailures() User
	// ResetPassword also unlocks the account, so a locked-out user can log in
	// with the new password at once.
	ResetPassword(password Password) User
	// ChangePassword also unlocks the account like ResetPassword (SPEC-014).
	ChangePassword(password Password) (User, error)
	// SetPassword keeps the failure count and lock: an account without a
	// password is never locked, so both are still their initial values
	// (SPEC-014).
	SetPassword(password Password) (User, error)
	// ChangeEmail leaves rejecting the current or a taken address to the
	// caller, which needs the repository to check it (SPEC-014).
	ChangeEmail(email Email) User
}

type userEntity struct {
	id               uuid.UUID
	email            Email
	displayName      string
	passwordHash     string
	failedLoginCount int
	lockedUntil      *time.Time
}

// New requires a Password so that every creation path except
// NewWithoutPassword goes through the password rules (SPEC-012).
func New(id uuid.UUID, email Email, displayName string, password Password) User {
	return &userEntity{id: id, email: email, displayName: displayName, passwordHash: password.Hash()}
}

// NewWithoutPassword is the only creation path that skips Password, and is
// reserved for SSO sign-up (SPEC-012).
func NewWithoutPassword(id uuid.UUID, email Email, displayName string) User {
	return &userEntity{id: id, email: email, displayName: displayName}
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
func (u *userEntity) HasPassword() bool       { return u.passwordHash != "" }
func (u *userEntity) PasswordHash() string    { return u.passwordHash }
func (u *userEntity) FailedLoginCount() int   { return u.failedLoginCount }
func (u *userEntity) LockedUntil() *time.Time { return copyTime(u.lockedUntil) }

func (u *userEntity) IsLocked(now time.Time) bool {
	return u.lockedUntil != nil && u.lockedUntil.After(now)
}

func (u *userEntity) RecordLoginFailure(now time.Time) (User, bool) {
	c := u.clone()
	// Without a password there is nothing to guess, so failures are not
	// counted (SPEC-012).
	if !u.HasPassword() || u.IsLocked(now) {
		return c, false
	}
	c.failedLoginCount++
	if c.failedLoginCount < MaxFailedLoginAttempts {
		return c, false
	}
	// Counting restarts from zero after the lock expires because failures
	// while locked are not counted.
	lockedUntil := now.Add(LockDuration)
	c.failedLoginCount = 0
	c.lockedUntil = &lockedUntil
	return c, true
}

func (u *userEntity) ClearLoginFailures() User { return u.cleared() }

func (u *userEntity) ResetPassword(password Password) User {
	c := u.cleared()
	c.passwordHash = password.Hash()
	return c
}

func (u *userEntity) ChangePassword(password Password) (User, error) {
	if !u.HasPassword() {
		return nil, fmt.Errorf("%w", ErrPasswordNotSet)
	}
	return u.ResetPassword(password), nil
}

func (u *userEntity) SetPassword(password Password) (User, error) {
	if u.HasPassword() {
		return nil, fmt.Errorf("%w", ErrPasswordAlreadySet)
	}
	c := u.clone()
	c.passwordHash = password.Hash()
	return c, nil
}

func (u *userEntity) ChangeEmail(email Email) User {
	c := u.clone()
	c.email = email
	return c
}

func (u *userEntity) ComparePassword(password LoginPassword) error {
	// The caller spends the dummy bcrypt cost for timing (SPEC-012), so
	// relying on bcrypt rejecting an empty hash is not needed here.
	if !u.HasPassword() {
		return fmt.Errorf("%w", ErrPasswordMismatch)
	}
	return compareHash(u.passwordHash, password.plain)
}

func (u *userEntity) cleared() *userEntity {
	c := u.clone()
	c.failedLoginCount = 0
	c.lockedUntil = nil
	return c
}

func (u *userEntity) clone() *userEntity {
	c := *u
	c.lockedUntil = copyTime(u.lockedUntil)
	return &c
}

func copyTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	c := *t
	return &c
}
