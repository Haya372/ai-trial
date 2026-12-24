package twofactorchallenge

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/twofactorchallenge Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores two-factor challenges (two_factor_challenges) keyed by
// the hash of their plaintext token (ADR-033). Implementations never receive
// or persist the plaintext.
type Repository interface {
	// FindByTokenHash looks up the challenge without a row lock. The second
	// step uses it before BEGIN to learn the user ID, because the users row
	// must be locked before the challenge row (SPEC-016). It returns the
	// challenge even if expired, and ErrTwoFactorChallengeNotFound only when
	// no row matches.
	FindByTokenHash(ctx context.Context, tokenHash TokenHash) (TwoFactorChallenge, error)
	// FindByTokenHashForUpdate locks the matching row (SELECT ... FOR UPDATE)
	// so concurrent uses of one challenge serialize; call it inside a
	// transaction (ADR-024). It returns the challenge even if expired, and
	// ErrTwoFactorChallengeNotFound only when no row matches.
	FindByTokenHashForUpdate(ctx context.Context, tokenHash TokenHash) (TwoFactorChallenge, error)
	// Create keeps the user's other challenges, so that signing in on several
	// devices at once does not cancel each other (SPEC-016).
	Create(ctx context.Context, c TwoFactorChallenge) error
	Delete(ctx context.Context, tokenHash TokenHash) error
	// DeleteByUserID deletes every challenge of the user, for password
	// changes, resets and setup and for disabling two-factor authentication
	// (SPEC-016).
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
}
