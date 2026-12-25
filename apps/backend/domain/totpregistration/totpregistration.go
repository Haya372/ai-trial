package totpregistration

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
)

// ExpiryDuration is how long a started registration can be confirmed
// (SPEC-016).
const ExpiryDuration = 10 * time.Minute

var errBrokenInvariant = errors.New("TOTP registration invariant broken")

// TotpRegistration is a pending two-factor registration: a new secret,
// encrypted, waiting for the user to confirm it with a code (SPEC-016). It is
// a separate aggregate from User, and a user has at most one.
type TotpRegistration interface {
	UserID() uuid.UUID
	EncryptedSecret() totp.EncryptedSecret
	KeyVersion() totp.KeyVersion
	SessionID() uuid.UUID
	ExpiresAt() time.Time
	CreatedAt() time.Time
	// IsExpired reports whether now is at or after ExpiresAt.
	IsExpired(now time.Time) bool
	// CheckConfirmable returns ErrTotpRegistrationSessionMismatch unless
	// sessionID started the registration, and ErrTotpRegistrationExpired if
	// it has expired.
	CheckConfirmable(sessionID uuid.UUID, now time.Time) error
	// VerifyCode returns the time step whose code equals plainCode, among
	// the current one and one on either side, or ErrTotpCodeMismatch.
	VerifyCode(cipher totp.SecretCipher, plainCode string, now time.Time) (int64, error)
	// Confirm checks CheckConfirmable and VerifyCode, then creates the
	// credential with RecoveryCodeCount new recovery codes. Its
	// LastUsedTimeStep is the matched step, so the confirming code cannot be
	// used again to sign in. If KeyVersion is older than cipher's newest, the
	// credential holds the secret re-encrypted with the newest key (SPEC-016,
	// ADR-051 decisions 5 and 7).
	Confirm(
		p ConfirmParams,
		cipher totp.SecretCipher,
		hasher twofactorcredential.RecoveryCodeHasher,
	) (twofactorcredential.TwoFactorCredential, []twofactorcredential.PlainRecoveryCode, error)
}

type ConfirmParams struct {
	SessionID uuid.UUID
	PlainCode string
	Now       time.Time
}

type registrationEntity struct {
	userID          uuid.UUID
	encryptedSecret totp.EncryptedSecret
	keyVersion      totp.KeyVersion
	sessionID       uuid.UUID
	expiresAt       time.Time
	createdAt       time.Time
}

type StartParams struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Now       time.Time
}

// Start generates a new secret and returns the registration holding it
// encrypted. The plaintext secret is returned separately because it is shown
// only in the starting response.
func Start(p StartParams, cipher totp.SecretCipher) (TotpRegistration, totp.Secret, error) {
	secret, err := totp.GenerateSecret()
	if err != nil {
		return nil, totp.Secret{}, err
	}
	enc, version, err := cipher.Encrypt(p.UserID, secret)
	if err != nil {
		return nil, totp.Secret{}, fmt.Errorf("encrypt TOTP secret (user %s): %w", p.UserID, err)
	}
	return &registrationEntity{
		userID:          p.UserID,
		encryptedSecret: enc,
		keyVersion:      version,
		sessionID:       p.SessionID,
		expiresAt:       p.Now.Add(ExpiryDuration),
		createdAt:       p.Now,
	}, secret, nil
}

type RestoreParams struct {
	UserID          uuid.UUID
	EncryptedSecret totp.EncryptedSecret
	KeyVersion      totp.KeyVersion
	SessionID       uuid.UUID
	ExpiresAt       time.Time
	CreatedAt       time.Time
}

// Restore rebuilds a registration read from storage and rejects one that
// breaks the aggregate's invariants. The error names only the user ID.
func Restore(p RestoreParams) (TotpRegistration, error) {
	if len(p.EncryptedSecret.Bytes()) == 0 {
		return nil, fmt.Errorf("%w: empty encrypted secret (user %s)", errBrokenInvariant, p.UserID)
	}
	if _, err := totp.NewKeyVersion(int(p.KeyVersion)); err != nil {
		return nil, fmt.Errorf("%w: %w (user %s)", errBrokenInvariant, err, p.UserID)
	}
	if !p.ExpiresAt.After(p.CreatedAt) {
		return nil, fmt.Errorf(
			"%w: expires_at not after created_at (user %s)",
			errBrokenInvariant,
			p.UserID,
		)
	}
	return &registrationEntity{
		userID:          p.UserID,
		encryptedSecret: p.EncryptedSecret,
		keyVersion:      p.KeyVersion,
		sessionID:       p.SessionID,
		expiresAt:       p.ExpiresAt,
		createdAt:       p.CreatedAt,
	}, nil
}

func (r *registrationEntity) UserID() uuid.UUID                     { return r.userID }
func (r *registrationEntity) EncryptedSecret() totp.EncryptedSecret { return r.encryptedSecret }
func (r *registrationEntity) KeyVersion() totp.KeyVersion           { return r.keyVersion }
func (r *registrationEntity) SessionID() uuid.UUID                  { return r.sessionID }
func (r *registrationEntity) ExpiresAt() time.Time                  { return r.expiresAt }
func (r *registrationEntity) CreatedAt() time.Time                  { return r.createdAt }

func (r *registrationEntity) IsExpired(now time.Time) bool {
	return !now.Before(r.expiresAt)
}

func (r *registrationEntity) CheckConfirmable(sessionID uuid.UUID, now time.Time) error {
	if sessionID != r.sessionID {
		return ErrTotpRegistrationSessionMismatch
	}
	if r.IsExpired(now) {
		return ErrTotpRegistrationExpired
	}
	return nil
}

func (r *registrationEntity) VerifyCode(
	cipher totp.SecretCipher,
	plainCode string,
	now time.Time,
) (int64, error) {
	secret, err := r.decrypt(cipher)
	if err != nil {
		return 0, err
	}
	return matchStep(secret, plainCode, now)
}

func (r *registrationEntity) Confirm(
	p ConfirmParams,
	cipher totp.SecretCipher,
	hasher twofactorcredential.RecoveryCodeHasher,
) (twofactorcredential.TwoFactorCredential, []twofactorcredential.PlainRecoveryCode, error) {
	if err := r.CheckConfirmable(p.SessionID, p.Now); err != nil {
		return nil, nil, err
	}
	secret, err := r.decrypt(cipher)
	if err != nil {
		return nil, nil, err
	}
	step, err := matchStep(secret, p.PlainCode, p.Now)
	if err != nil {
		return nil, nil, err
	}
	enc, version := r.encryptedSecret, r.keyVersion
	if version < cipher.CurrentKeyVersion() {
		enc, version, err = cipher.Encrypt(r.userID, secret)
		if err != nil {
			return nil, nil, fmt.Errorf("re-encrypt TOTP secret (user %s): %w", r.userID, err)
		}
	}
	return twofactorcredential.Enable(twofactorcredential.EnableParams{
		UserID:           r.userID,
		EncryptedSecret:  enc,
		KeyVersion:       version,
		LastUsedTimeStep: step,
		Now:              p.Now,
	}, hasher)
}

func (r *registrationEntity) decrypt(cipher totp.SecretCipher) (totp.Secret, error) {
	secret, err := cipher.Decrypt(r.userID, r.encryptedSecret, r.keyVersion)
	if err != nil {
		return totp.Secret{}, fmt.Errorf("decrypt TOTP registration secret (user %s): %w", r.userID, err)
	}
	return secret, nil
}

func matchStep(secret totp.Secret, plainCode string, now time.Time) (int64, error) {
	// No code has been used with this secret yet, so no step is skipped.
	step, ok := totp.MatchTimeStep(secret, plainCode, now, math.MinInt64)
	if !ok {
		return 0, twofactorcredential.ErrTotpCodeMismatch
	}
	return step, nil
}
