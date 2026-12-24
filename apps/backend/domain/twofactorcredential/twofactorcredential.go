package twofactorcredential

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

var errBrokenInvariant = errors.New("two-factor credential invariant broken")

// TwoFactorCredential is a user's enabled two-factor authentication: the
// encrypted TOTP secret and the unused recovery codes (SPEC-016). It is a
// separate aggregate from User. Operations return a new value and leave the
// receiver unchanged.
type TwoFactorCredential interface {
	UserID() uuid.UUID
	EncryptedSecret() totp.EncryptedSecret
	KeyVersion() totp.KeyVersion
	LastUsedTimeStep() int64
	EnabledAt() time.Time
	CreatedAt() time.Time
	RecoveryCodes() []RecoveryCode
	// VerifyCode returns ErrTotpCodeMismatch unless plainCode matches a step
	// after LastUsedTimeStep. On a match the result records that step and,
	// if KeyVersion is older than cipher's newest, holds the secret
	// re-encrypted with the newest key (ADR-051 decision 7).
	VerifyCode(
		cipher totp.SecretCipher,
		plainCode string,
		now time.Time,
	) (TwoFactorCredential, error)
	// ConsumeRecoveryCode returns ErrRecoveryCodeMismatch unless plainCode,
	// once normalized, matches an unused recovery code.
	ConsumeRecoveryCode(
		hasher RecoveryCodeHasher,
		plainCode string,
	) (RecoveryCodeConsumption, error)
	// ReissueRecoveryCodes replaces every recovery code with
	// RecoveryCodeCount new ones and returns their plaintext.
	ReissueRecoveryCodes(
		hasher RecoveryCodeHasher,
		now time.Time,
	) (TwoFactorCredential, []PlainRecoveryCode, error)
}

// RecoveryCodeConsumption is the result of a matched recovery code. Consumed
// is the code to delete from storage.
type RecoveryCodeConsumption struct {
	Credential TwoFactorCredential
	Consumed   RecoveryCode
	Remaining  int
}

type credentialEntity struct {
	userID           uuid.UUID
	encryptedSecret  totp.EncryptedSecret
	keyVersion       totp.KeyVersion
	lastUsedTimeStep int64
	enabledAt        time.Time
	createdAt        time.Time
	recoveryCodes    []RecoveryCode
}

type EnableParams struct {
	UserID          uuid.UUID
	EncryptedSecret totp.EncryptedSecret
	KeyVersion      totp.KeyVersion
	// LastUsedTimeStep is the step of the code that confirmed the
	// registration, so that code cannot be used again to sign in (SPEC-016).
	LastUsedTimeStep int64
	Now              time.Time
}

// Enable creates the credential with RecoveryCodeCount new recovery codes and
// returns their plaintext, which is shown only in the enabling response.
func Enable(
	p EnableParams,
	hasher RecoveryCodeHasher,
) (TwoFactorCredential, []PlainRecoveryCode, error) {
	c := &credentialEntity{
		userID:           p.UserID,
		encryptedSecret:  p.EncryptedSecret,
		keyVersion:       p.KeyVersion,
		lastUsedTimeStep: p.LastUsedTimeStep,
		enabledAt:        p.Now,
		createdAt:        p.Now,
	}
	if err := c.validate(); err != nil {
		return nil, nil, err
	}
	codes, plains, err := issueRecoveryCodes(p.UserID, hasher, p.Now)
	if err != nil {
		return nil, nil, err
	}
	c.recoveryCodes = codes
	return c, plains, nil
}

type RestoreParams struct {
	UserID           uuid.UUID
	EncryptedSecret  totp.EncryptedSecret
	KeyVersion       totp.KeyVersion
	LastUsedTimeStep int64
	EnabledAt        time.Time
	CreatedAt        time.Time
	RecoveryCodes    []RecoveryCode
}

// Restore rebuilds a credential read from storage and rejects one that breaks
// the aggregate's invariants. The error names only the user ID.
func Restore(p RestoreParams) (TwoFactorCredential, error) {
	c := &credentialEntity{
		userID:           p.UserID,
		encryptedSecret:  p.EncryptedSecret,
		keyVersion:       p.KeyVersion,
		lastUsedTimeStep: p.LastUsedTimeStep,
		enabledAt:        p.EnabledAt,
		createdAt:        p.CreatedAt,
		recoveryCodes:    slices.Clone(p.RecoveryCodes),
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	if len(c.recoveryCodes) > RecoveryCodeCount {
		return nil, fmt.Errorf(
			"%w: %d recovery codes (user %s)",
			errBrokenInvariant,
			len(c.recoveryCodes),
			c.userID,
		)
	}
	seen := make(map[CodeHash]bool, len(c.recoveryCodes))
	for _, rc := range c.recoveryCodes {
		// ConsumeRecoveryCode hashes with each code's version, so one bad
		// version would turn every recovery code login into an error.
		if _, err := totp.NewKeyVersion(int(rc.keyVersion)); err != nil {
			return nil, fmt.Errorf("%w: recovery code %w (user %s)", errBrokenInvariant, err, c.userID)
		}
		if seen[rc.hash] {
			return nil, fmt.Errorf("%w: duplicate recovery code hash (user %s)", errBrokenInvariant, c.userID)
		}
		seen[rc.hash] = true
	}
	return c, nil
}

func (c *credentialEntity) UserID() uuid.UUID                     { return c.userID }
func (c *credentialEntity) EncryptedSecret() totp.EncryptedSecret { return c.encryptedSecret }
func (c *credentialEntity) KeyVersion() totp.KeyVersion           { return c.keyVersion }
func (c *credentialEntity) LastUsedTimeStep() int64               { return c.lastUsedTimeStep }
func (c *credentialEntity) EnabledAt() time.Time                  { return c.enabledAt }
func (c *credentialEntity) CreatedAt() time.Time                  { return c.createdAt }

func (c *credentialEntity) RecoveryCodes() []RecoveryCode { return slices.Clone(c.recoveryCodes) }

func (c *credentialEntity) VerifyCode(
	cipher totp.SecretCipher,
	plainCode string,
	now time.Time,
) (TwoFactorCredential, error) {
	secret, err := cipher.Decrypt(c.userID, c.encryptedSecret, c.keyVersion)
	if err != nil {
		return nil, fmt.Errorf("decrypt two-factor secret (user %s): %w", c.userID, err)
	}
	step, ok := totp.MatchTimeStep(secret, plainCode, now, c.lastUsedTimeStep)
	if !ok {
		return nil, ErrTotpCodeMismatch
	}
	next := c.clone()
	next.lastUsedTimeStep = step
	if c.keyVersion < cipher.CurrentKeyVersion() {
		enc, version, err := cipher.Encrypt(c.userID, secret)
		if err != nil {
			return nil, fmt.Errorf("re-encrypt two-factor secret (user %s): %w", c.userID, err)
		}
		next.encryptedSecret = enc
		next.keyVersion = version
	}
	return next, nil
}

func (c *credentialEntity) ConsumeRecoveryCode(
	hasher RecoveryCodeHasher,
	plainCode string,
) (RecoveryCodeConsumption, error) {
	normalized := normalizeRecoveryCode(plainCode)
	// A wrong-length input is not rejected early: it is hashed and compared
	// like a wrong code, so the response time does not tell them apart
	// (SPEC-016). No stored hash is of a wrong-length code, so it never matches.
	hashes := make(map[totp.KeyVersion]CodeHash)
	matched := -1
	for i, rc := range c.recoveryCodes {
		h, ok := hashes[rc.keyVersion]
		if !ok {
			var err error
			h, err = hasher.Hash(c.userID, normalized, rc.keyVersion)
			if err != nil {
				return RecoveryCodeConsumption{}, fmt.Errorf(
					"hash recovery code (user %s): %w",
					c.userID,
					err,
				)
			}
			hashes[rc.keyVersion] = h
		}
		if subtle.ConstantTimeCompare([]byte(h.value), []byte(rc.hash.value)) == 1 && matched < 0 {
			matched = i
		}
	}
	if matched < 0 {
		return RecoveryCodeConsumption{}, ErrRecoveryCodeMismatch
	}
	next := c.clone()
	next.recoveryCodes = slices.Delete(next.recoveryCodes, matched, matched+1)
	return RecoveryCodeConsumption{
		Credential: next,
		Consumed:   c.recoveryCodes[matched],
		Remaining:  len(next.recoveryCodes),
	}, nil
}

func (c *credentialEntity) ReissueRecoveryCodes(
	hasher RecoveryCodeHasher,
	now time.Time,
) (TwoFactorCredential, []PlainRecoveryCode, error) {
	codes, plains, err := issueRecoveryCodes(c.userID, hasher, now)
	if err != nil {
		return nil, nil, err
	}
	next := c.clone()
	next.recoveryCodes = codes
	return next, plains, nil
}

func (c *credentialEntity) validate() error {
	if len(c.encryptedSecret.Bytes()) == 0 {
		return fmt.Errorf("%w: empty encrypted secret (user %s)", errBrokenInvariant, c.userID)
	}
	if _, err := totp.NewKeyVersion(int(c.keyVersion)); err != nil {
		return fmt.Errorf("%w: %w (user %s)", errBrokenInvariant, err, c.userID)
	}
	if c.lastUsedTimeStep < 0 {
		return fmt.Errorf(
			"%w: negative last used time step (user %s)",
			errBrokenInvariant,
			c.userID,
		)
	}
	return nil
}

func (c *credentialEntity) clone() *credentialEntity {
	cp := *c
	cp.recoveryCodes = slices.Clone(c.recoveryCodes)
	return &cp
}
