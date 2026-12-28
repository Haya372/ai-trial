package twofactorcrypto_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/totp"
	"github.com/Haya372/ai-trial/backend/infrastructure/twofactorcrypto"
)

func newSecret(t *testing.T) totp.Secret {
	t.Helper()
	s, err := totp.GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret: %v", err)
	}
	return s
}

func TestSecretCipher_RoundTrip(t *testing.T) {
	c := twofactorcrypto.NewSecretCipher(mustParse(t, fmt.Sprintf("1:%s,2:%s", encodeKey(t, 32), encodeKey(t, 32))))
	userID := uuid.New()
	secret := newSecret(t)

	enc, version, err := c.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if version != 2 {
		t.Errorf("version = %d, want newest 2", version)
	}
	// Layout: nonce || ciphertext || tag.
	const nonceSize, tagSize = 12, 16
	if got, want := len(enc.Bytes()), nonceSize+totp.SecretLength+tagSize; got != want {
		t.Errorf("len(encrypted) = %d, want %d", got, want)
	}
	got, err := c.Decrypt(userID, enc, version)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(got.Bytes(), secret.Bytes()) {
		t.Error("decrypted secret differs from the original")
	}
}

func TestSecretCipher_NonceIsRandom(t *testing.T) {
	c := twofactorcrypto.NewSecretCipher(mustParse(t, "1:"+encodeKey(t, 32)))
	userID := uuid.New()
	secret := newSecret(t)
	a, _, err := c.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	b, _, err := c.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two encryptions of the same secret are identical")
	}
}

// The ciphertext must follow the documented layout exactly, so it is checked
// against an independent decryption with the HKDF-derived key and the
// documented AAD.
func TestSecretCipher_MatchesADR051Layout(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(i)
	}
	c := twofactorcrypto.NewSecretCipher(mustParse(t, "7:"+base64.RawURLEncoding.EncodeToString(raw)))
	userID := uuid.New()
	secret := newSecret(t)
	enc, _, err := c.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	key, err := hkdf.Key(sha256.New, raw, nil, "two-factor/totp-secret", 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("gcm: %v", err)
	}
	aad := binary.BigEndian.AppendUint16(append([]byte(nil), userID[:]...), 7)
	b := enc.Bytes()
	plain, err := gcm.Open(nil, b[:12], b[12:], aad)
	if err != nil {
		t.Fatalf("independent decryption failed: %v", err)
	}
	if !bytes.Equal(plain, secret.Bytes()) {
		t.Error("independently decrypted secret differs")
	}
}

func TestSecretCipher_DecryptWithOlderVersion(t *testing.T) {
	k1 := encodeKey(t, 32)
	old := twofactorcrypto.NewSecretCipher(mustParse(t, "1:"+k1))
	userID := uuid.New()
	secret := newSecret(t)
	enc, version, err := old.Encrypt(userID, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	rotated := twofactorcrypto.NewSecretCipher(mustParse(t, fmt.Sprintf("1:%s,2:%s", k1, encodeKey(t, 32))))
	got, err := rotated.Decrypt(userID, enc, version)
	if err != nil {
		t.Fatalf("Decrypt with older version: %v", err)
	}
	if !bytes.Equal(got.Bytes(), secret.Bytes()) {
		t.Error("decrypted secret differs")
	}
}

func TestSecretCipher_DecryptFails(t *testing.T) {
	keys := mustParse(t, fmt.Sprintf("1:%s,2:%s", encodeKey(t, 32), encodeKey(t, 32)))
	c := twofactorcrypto.NewSecretCipher(keys)
	userID := uuid.New()
	enc, version, err := c.Encrypt(userID, newSecret(t))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	tampered := enc.Bytes()
	tampered[len(tampered)-1] ^= 0x01
	tamperedEnc, err := totp.NewEncryptedSecret(tampered)
	if err != nil {
		t.Fatalf("NewEncryptedSecret: %v", err)
	}
	short, err := totp.NewEncryptedSecret([]byte{1, 2, 3})
	if err != nil {
		t.Fatalf("NewEncryptedSecret: %v", err)
	}

	cases := map[string]struct {
		userID  uuid.UUID
		enc     totp.EncryptedSecret
		version totp.KeyVersion
	}{
		"another user":     {uuid.New(), enc, version},
		"another version":  {userID, enc, 1},
		"unknown version":  {userID, enc, 3},
		"tampered":         {userID, tamperedEnc, version},
		"shorter than tag": {userID, short, version},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := c.Decrypt(tc.userID, tc.enc, tc.version); err == nil {
				t.Error("Decrypt() error = nil, want error")
			}
		})
	}
}

func TestRecoveryCodeHasher_MatchesADR052(t *testing.T) {
	raw := make([]byte, 32)
	for i := range raw {
		raw[i] = byte(255 - i)
	}
	h := twofactorcrypto.NewRecoveryCodeHasher(mustParse(t, "4:"+base64.RawURLEncoding.EncodeToString(raw)))
	userID := uuid.New()

	got, err := h.Hash(userID, "abcde12345", 4)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}

	key, err := hkdf.Key(sha256.New, raw, nil, "two-factor/recovery-code", 32)
	if err != nil {
		t.Fatalf("hkdf: %v", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(userID.String()))
	mac.Write([]byte{0})
	mac.Write([]byte("abcde12345"))
	if want := hex.EncodeToString(mac.Sum(nil)); got.String() != want {
		t.Errorf("Hash() = %s, want %s", got, want)
	}
	if h.CurrentKeyVersion() != 4 {
		t.Errorf("CurrentKeyVersion() = %d, want 4", h.CurrentKeyVersion())
	}
}

func TestRecoveryCodeHasher_DependsOnUserAndVersion(t *testing.T) {
	h := twofactorcrypto.NewRecoveryCodeHasher(mustParse(t, fmt.Sprintf("1:%s,2:%s", encodeKey(t, 32), encodeKey(t, 32))))
	userID := uuid.New()
	base, err := h.Hash(userID, "abcde12345", 1)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	otherUser, err := h.Hash(uuid.New(), "abcde12345", 1)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	otherVersion, err := h.Hash(userID, "abcde12345", 2)
	if err != nil {
		t.Fatalf("Hash: %v", err)
	}
	if base == otherUser {
		t.Error("hash does not depend on the user ID")
	}
	if base == otherVersion {
		t.Error("hash does not depend on the key version")
	}
	if _, err := h.Hash(userID, "abcde12345", 3); err == nil {
		t.Error("Hash() with unknown version error = nil, want error")
	}
}
