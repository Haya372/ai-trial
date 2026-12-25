package session

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/session Repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Repository stores sessions keyed by the hash of their plaintext token (ADR-033).
// Implementations never receive or persist the plaintext token.
type Repository interface {
	Create(
		ctx context.Context, userID uuid.UUID, tokenHash TokenHash, expiresAt time.Time, issuedVia IssuedVia,
	) (Session, error)
	// FindActiveByTokenHash returns the session only if it exists and has not expired.
	// Returns nil, nil when the session does not exist or is expired.
	FindActiveByTokenHash(ctx context.Context, tokenHash TokenHash) (Session, error)
	// Update saves s's reauthentication time, or returns ErrSessionNotFound if
	// the row is gone.
	Update(ctx context.Context, s Session) error
	// ExistsByID reports whether the session is still stored, whether or not
	// it has expired. A password change or setup calls it after locking the
	// users row to learn whether a concurrent one already signed this session
	// out (SPEC-014).
	ExistsByID(ctx context.Context, id uuid.UUID) (bool, error)
	// LockByID reports whether the session is still stored and, if so, keeps
	// it from being deleted until the transaction ends (SELECT ... FOR KEY
	// SHARE). A caller that inserts a row referencing the session uses it, so
	// a concurrent logout cannot break the foreign key (SPEC-016).
	LockByID(ctx context.Context, id uuid.UUID) (bool, error)
	DeleteByTokenHash(ctx context.Context, tokenHash TokenHash) error
	// DeleteByUserID deletes every session of the user, signing out all
	// devices. A password reset calls it in the same transaction as the
	// password update (SPEC-011, ADR-024).
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
	// DeleteOthersByUserID deletes the user's sessions except keepID, signing
	// out the other devices after a password change (SPEC-014).
	DeleteOthersByUserID(ctx context.Context, userID, keepID uuid.UUID) error
}
