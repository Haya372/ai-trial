package passwordresettoken

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/passwordresettoken Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores password reset tokens keyed by the hash of their plaintext
// token (ADR-033). Implementations never receive or persist the plaintext.
type Repository interface {
	// DeleteByUserID deletes the user's token, if any, so that a new one can be
	// issued. Call it in the same transaction, after locking the users row
	// (user.Repository.FindByIDForUpdate); it fails outside a transaction.
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
	// Create fails while the user still has a token, because storage keeps at
	// most one token per user (SPEC-011). Call DeleteByUserID first.
	Create(ctx context.Context, t PasswordResetToken) error
	// FindByTokenHash looks up the token without a row lock. The reset flow
	// uses it before BEGIN to learn the user ID, because the users row must be
	// locked before the token row to avoid deadlocks (SPEC-011). It returns
	// the token even if expired, and ErrPasswordResetTokenNotFound only when
	// no row matches.
	FindByTokenHash(ctx context.Context, tokenHash TokenHash) (PasswordResetToken, error)
	// FindByTokenHashForUpdate locks the matching row (SELECT ... FOR UPDATE)
	// so concurrent resets with the same token serialize; it must be called
	// inside a transaction (ADR-024). It returns the token even if expired so
	// callers can decide via IsExpired, and ErrPasswordResetTokenNotFound only
	// when no row matches.
	FindByTokenHashForUpdate(ctx context.Context, tokenHash TokenHash) (PasswordResetToken, error)
	Delete(ctx context.Context, id uuid.UUID) error
}
