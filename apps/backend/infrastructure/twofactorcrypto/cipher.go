package twofactorcrypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
)

var errDecrypt = errors.New("decrypt two-factor secret failed")

type secretCipher struct {
	aeads   map[totp.KeyVersion]cipher.AEAD
	current totp.KeyVersion
}

// NewSecretCipher returns the AES-256-GCM cipher of ADR-051.
func NewSecretCipher(keys MasterKeys) totp.SecretCipher {
	aeads := make(map[totp.KeyVersion]cipher.AEAD)
	for v, key := range keys.derive(totpKeyInfo) {
		block, err := aes.NewCipher(key)
		if err != nil {
			// aes.NewCipher fails only for a key length other than
			// 16, 24 or 32 bytes; derive always returns 32.
			panic(fmt.Sprintf("create AES cipher: %v", err))
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			// NewGCM fails only for a block size other than 16, which AES
			// never has.
			panic(fmt.Sprintf("create GCM: %v", err))
		}
		aeads[v] = gcm
	}
	return &secretCipher{aeads: aeads, current: keys.current}
}

// additionalData binds a ciphertext to its row's user and key version, so a
// ciphertext copied to another row fails to decrypt (ADR-051 decision 2).
// The version is written as a big-endian int16, which for the valid range
// 1..32767 is the same two bytes as an unsigned one.
func additionalData(userID uuid.UUID, version totp.KeyVersion) []byte {
	aad, err := binary.Append(append([]byte(nil), userID[:]...), binary.BigEndian, int16(version))
	if err != nil {
		// binary.Append fails only for a type without a fixed size; int16
		// has one.
		panic(fmt.Sprintf("encode additional data: %v", err))
	}
	return aad
}

func (c *secretCipher) Encrypt(
	userID uuid.UUID,
	secret totp.Secret,
) (totp.EncryptedSecret, totp.KeyVersion, error) {
	aead := c.aeads[c.current]
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return totp.EncryptedSecret{}, 0, fmt.Errorf("generate nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, secret.Bytes(), additionalData(userID, c.current))
	enc, err := totp.NewEncryptedSecret(sealed)
	if err != nil {
		return totp.EncryptedSecret{}, 0, err
	}
	return enc, c.current, nil
}

func (c *secretCipher) Decrypt(
	userID uuid.UUID,
	encrypted totp.EncryptedSecret,
	version totp.KeyVersion,
) (totp.Secret, error) {
	aead, ok := c.aeads[version]
	if !ok {
		return totp.Secret{}, fmt.Errorf("%w: version %d", errUnknownKeyVersion, version)
	}
	b := encrypted.Bytes()
	if len(b) < aead.NonceSize()+aead.Overhead() {
		return totp.Secret{}, errDecrypt
	}
	plain, err := aead.Open(nil, b[:aead.NonceSize()], b[aead.NonceSize():], additionalData(userID, version))
	if err != nil {
		// The GCM error says nothing useful and is replaced so that no
		// detail of the ciphertext reaches the log.
		return totp.Secret{}, errDecrypt
	}
	return totp.NewSecret(plain)
}

func (c *secretCipher) CurrentKeyVersion() totp.KeyVersion { return c.current }

type recoveryCodeHasher struct {
	keys    map[totp.KeyVersion][]byte
	current totp.KeyVersion
}

// NewRecoveryCodeHasher returns the HMAC-SHA256 hasher of ADR-052.
func NewRecoveryCodeHasher(keys MasterKeys) twofactorcredential.RecoveryCodeHasher {
	return &recoveryCodeHasher{keys: keys.derive(recoveryKeyInfo), current: keys.current}
}

func (h *recoveryCodeHasher) Hash(
	userID uuid.UUID,
	normalizedCode string,
	version totp.KeyVersion,
) (twofactorcredential.CodeHash, error) {
	key, ok := h.keys[version]
	if !ok {
		return twofactorcredential.CodeHash{}, fmt.Errorf("%w: version %d", errUnknownKeyVersion, version)
	}
	mac := hmac.New(sha256.New, key)
	// hash.Hash.Write never returns an error.
	_, _ = mac.Write([]byte(userID.String()))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(normalizedCode))
	return twofactorcredential.NewCodeHash(hex.EncodeToString(mac.Sum(nil)))
}

func (h *recoveryCodeHasher) CurrentKeyVersion() totp.KeyVersion { return h.current }
