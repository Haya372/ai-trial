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
	Create(ctx context.Context, userID uuid.UUID, tokenHash TokenHash, expiresAt time.Time) (Session, error)
	// FindActiveByTokenHash returns the session only if it exists and has not expired.
	// Returns nil, nil when the session does not exist or is expired.
	FindActiveByTokenHash(ctx context.Context, tokenHash TokenHash) (Session, error)
	// Update saves s's reauthentication time, or returns ErrSessionNotFound if
	// the row is gone.
	Update(ctx context.Context, s Session) error
	DeleteByTokenHash(ctx context.Context, tokenHash TokenHash) error
	// DeleteByUserID deletes every session of the user, signing out all
	// devices. A password reset calls it in the same transaction as the
	// password update (SPEC-011, ADR-024).
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
	// DeleteOthersByUserID deletes the user's sessions except keepID, signing
	// out the other devices after a password change (SPEC-014).
	DeleteOthersByUserID(ctx context.Context, userID, keepID uuid.UUID) error
}
