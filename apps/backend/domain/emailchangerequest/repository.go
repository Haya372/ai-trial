package emailchangerequest

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/emailchangerequest Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores confirmation links keyed by the hash of their plaintext
// token (ADR-033). Implementations never receive or persist the plaintext.
type Repository interface {
	// DeleteByUserID deletes the user's confirmation link, if any. Before
	// issuing a new one, call it in the same transaction after locking the
	// users row (user.Repository.FindByIDForUpdate) so concurrent requests
	// serialize; it fails outside a transaction.
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
	// Create fails while the user still has a confirmation link, because
	// storage keeps at most one per user (SPEC-014). Call DeleteByUserID
	// first.
	Create(ctx context.Context, r EmailChangeRequest) error
	// FindByTokenHash looks up the link without a row lock. The confirmation
	// flow uses it before BEGIN to learn the user ID and the new address,
	// because the advisory lock and the users row must be locked before the
	// link row to avoid deadlocks (SPEC-014). It returns the link even if
	// expired, and ErrEmailChangeRequestNotFound only when no row matches.
	FindByTokenHash(ctx context.Context, tokenHash TokenHash) (EmailChangeRequest, error)
	// FindByTokenHashForUpdate locks the matching row (SELECT ... FOR
	// UPDATE) so concurrent confirmations with the same token, and a new
	// request deleting it, serialize; it must be called inside a transaction
	// (ADR-024). It returns the link even if expired so callers can decide
	// via IsExpired, and ErrEmailChangeRequestNotFound only when no row
	// matches.
	FindByTokenHashForUpdate(ctx context.Context, tokenHash TokenHash) (EmailChangeRequest, error)
	Delete(ctx context.Context, id uuid.UUID) error
}
