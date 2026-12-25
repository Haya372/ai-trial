// Package twofactorcrypto implements the two-factor ports with the master
// keys of TWO_FACTOR_MASTER_KEYS: AES-256-GCM for TOTP secrets (ADR-051) and
// HMAC-SHA256 for recovery codes (ADR-052).
package twofactorcrypto

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Haya372/ai-trial/backend/domain/totp"
)

const (
	masterKeyLength = 32
	derivedKeyLen   = 32
	totpKeyInfo     = "two-factor/totp-secret"
	recoveryKeyInfo = "two-factor/recovery-code"
)

// Fixed messages so that no part of the configured value reaches the startup
// log (ADR-051 decision 6).
var (
	ErrMasterKeysEmpty     = errors.New("invalid TWO_FACTOR_MASTER_KEYS: must not be empty")
	ErrMasterKeysMalformed = errors.New(
		"invalid TWO_FACTOR_MASTER_KEYS: each entry must be <version>:<base64url key without padding>, separated by commas",
	)
	ErrMasterKeyVersion = errors.New(
		"invalid TWO_FACTOR_MASTER_KEYS: each version must be an integer from 1 to 32767",
	)
	ErrMasterKeyLength     = errors.New("invalid TWO_FACTOR_MASTER_KEYS: each key must be 32 bytes")
	ErrMasterKeyDuplicated = errors.New("invalid TWO_FACTOR_MASTER_KEYS: versions must not repeat")

	errUnknownKeyVersion = errors.New("no master key for the key version")
)

// MasterKeys holds the master key generations of TWO_FACTOR_MASTER_KEYS.
// Formatting it with fmt prints totp.Redacted.
type MasterKeys struct {
	keys    map[totp.KeyVersion][]byte
	current totp.KeyVersion
}

// ParseMasterKeys parses "<version>:<base64url key>,..." (ADR-051 decision 4).
func ParseMasterKeys(s string) (MasterKeys, error) {
	if strings.TrimSpace(s) == "" {
		return MasterKeys{}, ErrMasterKeysEmpty
	}
	keys := make(map[totp.KeyVersion][]byte)
	var current totp.KeyVersion
	for entry := range strings.SplitSeq(s, ",") {
		versionText, keyText, ok := strings.Cut(strings.TrimSpace(entry), ":")
		if !ok {
			return MasterKeys{}, ErrMasterKeysMalformed
		}
		n, err := strconv.Atoi(versionText)
		if err != nil {
			return MasterKeys{}, ErrMasterKeyVersion
		}
		version, err := totp.NewKeyVersion(n)
		if err != nil {
			return MasterKeys{}, ErrMasterKeyVersion
		}
		key, err := base64.RawURLEncoding.DecodeString(keyText)
		if err != nil {
			return MasterKeys{}, ErrMasterKeysMalformed
		}
		if len(key) != masterKeyLength {
			return MasterKeys{}, ErrMasterKeyLength
		}
		if _, dup := keys[version]; dup {
			return MasterKeys{}, ErrMasterKeyDuplicated
		}
		keys[version] = key
		current = max(current, version)
	}
	return MasterKeys{keys: keys, current: current}, nil
}

// CurrentKeyVersion is the newest generation, used for new encryption and
// new recovery codes (ADR-051 decision 5).
func (k MasterKeys) CurrentKeyVersion() totp.KeyVersion { return k.current }

func (MasterKeys) String() string { return totp.Redacted }

// Format prints the placeholder for every verb, as totp.Secret does.
func (MasterKeys) Format(f fmt.State, _ rune) {
	// fmt.State writes to fmt's in-memory buffer, which never fails, and
	// Format has no way to report an error anyway.
	if _, err := f.Write([]byte(totp.Redacted)); err != nil {
		return
	}
}

// derive returns one key per generation for the given purpose. Distinct info
// strings keep the secret and recovery code keys independent (ADR-051
// decision 3).
func (k MasterKeys) derive(info string) map[totp.KeyVersion][]byte {
	out := make(map[totp.KeyVersion][]byte, len(k.keys))
	for v, master := range k.keys {
		key, err := hkdf.Key(sha256.New, master, nil, info, derivedKeyLen)
		if err != nil {
			// hkdf.Key fails only when the requested length exceeds
			// 255*32 bytes, which derivedKeyLen never does.
			panic(fmt.Sprintf("derive two-factor key: %v", err))
		}
		out[v] = key
	}
	return out
}
