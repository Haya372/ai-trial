// Package twofactortest provides in-memory implementations of the
// two-factor ports (totp.SecretCipher, twofactorcredential.RecoveryCodeHasher)
// for tests. They are not secure and must not be wired into the server.
package twofactortest

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/domain/twofactorcredential"
)

var errDecrypt = errors.New("fake cipher: ciphertext does not match user or key version")

// Cipher "encrypts" by prefixing the key version and user ID, like the
// real cipher's AAD, so decrypting for another user or version fails as
// the real one does.
type Cipher struct {
	Current totp.KeyVersion
}

func (c Cipher) Encrypt(
	userID uuid.UUID,
	secret totp.Secret,
) (totp.EncryptedSecret, totp.KeyVersion, error) {
	e, err := totp.NewEncryptedSecret(append(header(userID, c.Current), secret.Bytes()...))
	return e, c.Current, err
}

func (c Cipher) Decrypt(
	userID uuid.UUID,
	encrypted totp.EncryptedSecret,
	version totp.KeyVersion,
) (totp.Secret, error) {
	h := header(userID, version)
	b := encrypted.Bytes()
	if !bytes.HasPrefix(b, h) {
		return totp.Secret{}, errDecrypt
	}
	return totp.NewSecret(b[len(h):])
}

func (c Cipher) CurrentKeyVersion() totp.KeyVersion { return c.Current }

func header(userID uuid.UUID, version totp.KeyVersion) []byte {
	return append(fmt.Appendf(nil, "v%d:", version), userID[:]...)
}

// Hasher computes HMAC-SHA256 as the real hasher does, with a fixed
// key per version.
type Hasher struct {
	Current totp.KeyVersion
}

func (h Hasher) Hash(
	userID uuid.UUID,
	normalizedCode string,
	version totp.KeyVersion,
) (twofactorcredential.CodeHash, error) {
	mac := hmac.New(sha256.New, fmt.Appendf(nil, "fake-recovery-key-%d", version))
	mac.Write([]byte(userID.String()))
	mac.Write([]byte{0})
	mac.Write([]byte(normalizedCode))
	return twofactorcredential.NewCodeHash(hex.EncodeToString(mac.Sum(nil)))
}

func (h Hasher) CurrentKeyVersion() totp.KeyVersion { return h.Current }
