package useridentity

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/useridentity Repository

import (
	"context"

	"github.com/google/uuid"
)

type Repository interface {
	// Create returns ErrIdentityAlreadyLinked when the IdP account is already
	// linked to an account, or the account already has an identity at the
	// same IdP (the UNIQUE indexes on (provider, subject) and
	// (user_id, provider)).
	Create(ctx context.Context, i UserIdentity) error
	// FindByProviderSubject returns ErrUserIdentityNotFound when the IdP
	// account is not linked.
	FindByProviderSubject(ctx context.Context, provider, subject string) (UserIdentity, error)
	// FindByUserIDAndProvider returns ErrUserIdentityNotFound when the account
	// has no identity at provider. The callback uses it to refuse an account
	// that already has a different IdP account at the same IdP (SPEC-012).
	FindByUserIDAndProvider(ctx context.Context, userID uuid.UUID, provider string) (UserIdentity, error)
	// DeleteByUserIDAndProvider returns nil even when the account has no
	// identity at provider, so an unlink repeated from a stale tab succeeds
	// (SPEC-014).
	DeleteByUserIDAndProvider(ctx context.Context, userID uuid.UUID, provider string) error
}
