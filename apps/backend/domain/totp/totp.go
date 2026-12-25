// Package totp holds the TOTP (RFC 6238) secret, its encrypted form and the
// code matching shared by TwoFactorCredential and TotpRegistration (SPEC-016).
package totp

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pquerna/otp"
	pqtotp "github.com/pquerna/otp/totp"
)

const (
	// SecretLength is 20 bytes (160 bits), the length RFC 4226 recommends.
	SecretLength  = 20
	PeriodSeconds = 30
	Digits        = 6
	// MaxKeyVersion is the largest value of the SMALLINT key_version column.
	MaxKeyVersion = 32767
)

var (
	errInvalidSecret          = errors.New("invalid TOTP secret")
	errInvalidEncryptedSecret = errors.New("invalid encrypted TOTP secret")
	errInvalidKeyVersion      = errors.New("invalid key version")
)

var base32NoPadding = base32.StdEncoding.WithPadding(base32.NoPadding)

// Redacted is what fmt prints for a Secret or a plaintext recovery code.
const Redacted = "[REDACTED]"

// Secret is a plaintext TOTP secret. Formatting the value itself with fmt
// prints Redacted (data-handling-guidelines). fmt cannot call methods on
// unexported struct fields, so keep a Secret out of unexported fields of
// values that may be formatted or logged.
type Secret struct {
	b []byte
}

func GenerateSecret() (Secret, error) {
	b := make([]byte, SecretLength)
	if _, err := rand.Read(b); err != nil {
		return Secret{}, err
	}
	return Secret{b: b}, nil
}

// NewSecret wraps a decrypted secret. The error never includes the bytes.
func NewSecret(b []byte) (Secret, error) {
	if len(b) != SecretLength {
		return Secret{}, fmt.Errorf("%w: %d bytes", errInvalidSecret, len(b))
	}
	return Secret{b: append([]byte(nil), b...)}, nil
}

func (s Secret) Bytes() []byte { return append([]byte(nil), s.b...) }

// Base32 is the form shown to the user and put in the registration URI
// (SPEC-016: uppercase, no padding).
func (s Secret) Base32() string { return base32NoPadding.EncodeToString(s.b) }

func (Secret) String() string { return Redacted }

// Format prints the placeholder for every verb: String alone is skipped by
// verbs such as %d and %x, which would print the bytes.
func (Secret) Format(f fmt.State, _ rune) {
	// fmt.State writes to fmt's in-memory buffer, which never fails, and
	// Format has no way to report an error anyway.
	if _, err := f.Write([]byte(Redacted)); err != nil {
		return
	}
}

// EncryptedSecret is a Secret encrypted by a SecretCipher (ADR-051).
type EncryptedSecret struct {
	b []byte
}

func NewEncryptedSecret(b []byte) (EncryptedSecret, error) {
	if len(b) == 0 {
		return EncryptedSecret{}, errInvalidEncryptedSecret
	}
	return EncryptedSecret{b: append([]byte(nil), b...)}, nil
}

func (e EncryptedSecret) Bytes() []byte { return append([]byte(nil), e.b...) }

// KeyVersion is the generation of the master key (ADR-051). Recovery code
// HMAC keys are derived from the same master key, so they share it (ADR-052).
type KeyVersion int16

func NewKeyVersion(v int) (KeyVersion, error) {
	if v < 1 || v > MaxKeyVersion {
		return 0, fmt.Errorf("%w: %d", errInvalidKeyVersion, v)
	}
	return KeyVersion(v), nil
}

// SecretCipher encrypts secrets with the newest master key and decrypts them
// with the key of the stored generation (ADR-051). The user ID binds a
// ciphertext to its row, so decrypting it for another user fails.
type SecretCipher interface {
	Encrypt(userID uuid.UUID, secret Secret) (EncryptedSecret, KeyVersion, error)
	Decrypt(userID uuid.UUID, encrypted EncryptedSecret, version KeyVersion) (Secret, error)
	CurrentKeyVersion() KeyVersion
}

func TimeStepAt(now time.Time) int64 {
	return now.Unix() / PeriodSeconds
}

var validateOpts = pqtotp.ValidateOpts{
	Period:    PeriodSeconds,
	Digits:    otp.DigitsSix,
	Algorithm: otp.AlgorithmSHA1,
}

// MatchTimeStep reports the newest time step, among the current one and one
// step on either side (SPEC-016), whose code equals plainCode. Steps at or before
// lastUsed are skipped so an accepted code cannot be reused.
//
// totp.Validate is not used because it does not tell which step matched
// (ADR-053).
func MatchTimeStep(secret Secret, plainCode string, now time.Time, lastUsed int64) (int64, bool) {
	// The zero Secret would compute codes with an empty HMAC key, which
	// anyone can reproduce.
	if len(secret.b) != SecretLength {
		return 0, false
	}
	code := strings.TrimSpace(plainCode)
	if !IsSixDigits(code) {
		return 0, false
	}
	// Every step is checked and the newest match wins: if a code is valid for
	// two steps, recording the older one would let it be accepted again for
	// the newer one.
	current := TimeStepAt(now)
	matched, ok := int64(0), false
	for step := current - 1; step <= current+1; step++ {
		if step <= lastUsed {
			continue
		}
		want, err := pqtotp.GenerateCodeCustom(
			secret.Base32(),
			time.Unix(step*PeriodSeconds, 0),
			validateOpts,
		)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			matched, ok = step, true
		}
	}
	return matched, ok
}

// IsSixDigits reports whether s has the form of an authenticator code, which
// tells it from a recovery code where both are accepted (SPEC-016).
func IsSixDigits(s string) bool {
	if len(s) != Digits {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
