// Package securetoken generates and hashes the random secrets that are handed
// to a browser and stored only as a hash (ADR-033).
package securetoken

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
)

// byteLength is 32 bytes (256 bits) of randomness per ADR-033.
const byteLength = 32

// Generate returns 32 random bytes from crypto/rand, encoded as unpadded
// base64url so the value is safe in cookies and URLs.
func Generate() (string, error) {
	b := make([]byte, byteLength)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Hash returns the hex-encoded SHA-256 of value for storage and lookup.
func Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
