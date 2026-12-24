package twofactorcredential

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

const (
	RecoveryCodeCount  = 10
	RecoveryCodeLength = 10
	// crockfordAlphabet is Crockford's Base32 in lowercase: 0-9 and a-z
	// without i, l, o and u, which are easy to misread (SPEC-016).
	crockfordAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
)

var errEmptyCodeHash = errors.New("empty recovery code hash")

// CodeHash is the HMAC-SHA256 of a normalized recovery code, hex-encoded (ADR-052).
type CodeHash struct {
	value string
}

func NewCodeHash(value string) (CodeHash, error) {
	if value == "" {
		return CodeHash{}, errEmptyCodeHash
	}
	return CodeHash{value: value}, nil
}

func (h CodeHash) String() string { return h.value }

// RecoveryCodeHasher computes the stored hash of a recovery code with the
// HMAC key of the given master key generation (ADR-052).
type RecoveryCodeHasher interface {
	Hash(userID uuid.UUID, normalizedCode string, version totp.KeyVersion) (CodeHash, error)
	CurrentKeyVersion() totp.KeyVersion
}

// RecoveryCode is one unused recovery code as stored: only its hash.
type RecoveryCode struct {
	hash       CodeHash
	keyVersion totp.KeyVersion
	createdAt  time.Time
}

// NewRecoveryCode rebuilds a recovery code read from storage.
func NewRecoveryCode(hash CodeHash, keyVersion totp.KeyVersion, createdAt time.Time) RecoveryCode {
	return RecoveryCode{hash: hash, keyVersion: keyVersion, createdAt: createdAt}
}

func (r RecoveryCode) Hash() CodeHash              { return r.hash }
func (r RecoveryCode) KeyVersion() totp.KeyVersion { return r.keyVersion }
func (r RecoveryCode) CreatedAt() time.Time        { return r.createdAt }

// PlainRecoveryCode is a newly issued recovery code, handed out only in the
// response that issued it (SPEC-016). Formatting the value itself with fmt
// prints totp.Redacted; as with totp.Secret, keep it out of unexported
// fields of values that may be formatted or logged.
type PlainRecoveryCode struct {
	value string
}

// Display returns the code as shown to the user: xxxxx-xxxxx.
func (p PlainRecoveryCode) Display() string {
	return p.value[:RecoveryCodeLength/2] + "-" + p.value[RecoveryCodeLength/2:]
}

func (PlainRecoveryCode) String() string { return totp.Redacted }

// Format prints the placeholder for every verb, as totp.Secret does.
func (PlainRecoveryCode) Format(f fmt.State, _ rune) {
	// fmt.State writes to fmt's in-memory buffer, which never fails, and
	// Format has no way to report an error anyway.
	if _, err := f.Write([]byte(totp.Redacted)); err != nil {
		return
	}
}

func generatePlainRecoveryCode() (PlainRecoveryCode, error) {
	b := make([]byte, RecoveryCodeLength)
	if _, err := rand.Read(b); err != nil {
		return PlainRecoveryCode{}, err
	}
	// The alphabet has 32 letters, which divides 256, so masking a random
	// byte picks each letter with equal probability.
	for i := range b {
		b[i] = crockfordAlphabet[b[i]&byte(len(crockfordAlphabet)-1)]
	}
	return PlainRecoveryCode{value: string(b)}, nil
}

// normalizeRecoveryCode removes hyphens and whitespace anywhere and lowercases
// the rest (SPEC-016).
func normalizeRecoveryCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

func issueRecoveryCodes(
	userID uuid.UUID,
	hasher RecoveryCodeHasher,
	now time.Time,
) ([]RecoveryCode, []PlainRecoveryCode, error) {
	version := hasher.CurrentKeyVersion()
	codes := make([]RecoveryCode, 0, RecoveryCodeCount)
	plains := make([]PlainRecoveryCode, 0, RecoveryCodeCount)
	seen := make(map[string]bool, RecoveryCodeCount)
	for len(plains) < RecoveryCodeCount {
		p, err := generatePlainRecoveryCode()
		if err != nil {
			return nil, nil, err
		}
		// (user_id, code_hash) is unique in storage, so a duplicate (about
		// 1 in 2^44 per issue) would fail the insert.
		if seen[p.value] {
			continue
		}
		seen[p.value] = true
		h, err := hasher.Hash(userID, p.value, version)
		if err != nil {
			return nil, nil, err
		}
		codes = append(codes, NewRecoveryCode(h, version, now))
		plains = append(plains, p)
	}
	return codes, plains, nil
}
