package totpregistration

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/totpregistration Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores pending registrations (totp_registrations), at most one
// per user. Implementations receive only the encrypted secret.
type Repository interface {
	// FindByUserIDForUpdate locks the user's row (SELECT ... FOR UPDATE) so
	// concurrent confirmations serialize; call it inside a transaction
	// (ADR-024). It returns the registration even if expired, and
	// ErrTotpRegistrationNotFound only when the user has none.
	FindByUserIDForUpdate(ctx context.Context, userID uuid.UUID) (TotpRegistration, error)
	// Save deletes the user's existing registration, if any, and saves r,
	// because a new start replaces the old one (SPEC-016).
	Save(ctx context.Context, r TotpRegistration) error
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
}
