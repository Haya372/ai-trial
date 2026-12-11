package user

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/user Repository

import (
	"context"

	"github.com/google/uuid"
)

type Repository interface {
	Create(ctx context.Context, email Email, displayName string, password Password) (User, error)
	// CreateWithoutPassword creates a passwordless account for SSO sign-up
	// (SPEC-012). It returns ErrEmailTaken on a UNIQUE(email) violation.
	CreateWithoutPassword(ctx context.Context, email Email, displayName string) (User, error)
	FindByEmail(ctx context.Context, email Email) (User, error)
	// FindAllByEmailIgnoringCase returns every user whose email equals email
	// ignoring case, oldest first. More than one can match because emails are
	// unique only case-sensitively (SPEC-012). It returns an empty slice,
	// not an error, when nothing matches.
	FindAllByEmailIgnoringCase(ctx context.Context, email Email) ([]User, error)
	FindByID(ctx context.Context, id uuid.UUID) (User, error)
	// FindByIDForUpdate behaves like FindByID but locks the users row
	// (SELECT ... FOR UPDATE), so concurrent logins and password resets for
	// the same account serialize and judge the lock on fresh values. It must
	// be called inside a transaction (ADR-024).
	FindByIDForUpdate(ctx context.Context, id uuid.UUID) (User, error)
	// Update saves u's email, failed login count, lock time and password
	// hash. It returns ErrUserNotFound if the row is gone and ErrEmailTaken
	// on a UNIQUE(email) violation. Call it in the same transaction as
	// FindByIDForUpdate (ADR-024).
	Update(ctx context.Context, u User) error
	// Delete physically deletes the user along with everything the account
	// owns, or returns ErrUserNotFound if the row is gone (SPEC-014).
	Delete(ctx context.Context, id uuid.UUID) error
	// LockEmailIgnoringCase acquires a transaction-level advisory lock keyed
	// on the lower-cased email, serializing concurrent SSO registrations for
	// the same address. The lock is released when the transaction commits or
	// rolls back, so the check and the registration must run in the same
	// transaction (ADR-024).
	LockEmailIgnoringCase(ctx context.Context, email Email) error
}
