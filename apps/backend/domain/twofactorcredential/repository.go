package twofactorcredential

//go:generate go tool mockgen -destination=generated/repository.go -package=mock github.com/Haya372/ai-trial/backend/domain/twofactorcredential Repository

import (
	"context"

	"github.com/google/uuid"
)

// Repository stores a user's TwoFactorCredential (user_totp_credentials) and
// its recovery codes (user_recovery_codes). Implementations receive only the
// encrypted secret and code hashes, never plaintext.
type Repository interface {
	// FindByUserID returns ErrTwoFactorNotEnabled when the user has none.
	FindByUserID(ctx context.Context, userID uuid.UUID) (TwoFactorCredential, error)
	// FindByUserIDForUpdate locks the user_totp_credentials row
	// (SELECT ... FOR UPDATE) so concurrent verifications serialize on
	// LastUsedTimeStep; call it inside a transaction (ADR-024). It returns
	// ErrTwoFactorNotEnabled when the user has none.
	FindByUserIDForUpdate(ctx context.Context, userID uuid.UUID) (TwoFactorCredential, error)
	// Create saves the credential and its recovery codes. It returns
	// ErrTwoFactorAlreadyEnabled when the user already has one.
	Create(ctx context.Context, c TwoFactorCredential) error
	// UpdateVerification saves LastUsedTimeStep, and the encrypted secret
	// with its KeyVersion, after VerifyCode.
	UpdateVerification(ctx context.Context, c TwoFactorCredential) error
	// ReplaceRecoveryCodes deletes the user's recovery codes and saves c's.
	ReplaceRecoveryCodes(ctx context.Context, c TwoFactorCredential) error
	// DeleteRecoveryCode deletes one code after ConsumeRecoveryCode.
	DeleteRecoveryCode(ctx context.Context, userID uuid.UUID, code RecoveryCode) error
	CountRecoveryCodes(ctx context.Context, userID uuid.UUID) (int, error)
	// DeleteByUserID deletes the credential and every recovery code of the
	// user (disabling two-factor authentication).
	DeleteByUserID(ctx context.Context, userID uuid.UUID) error
}
