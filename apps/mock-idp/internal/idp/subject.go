package idp

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Subject derives the IdP account ID from the email so that the same email
// always maps to the same account across restarts (SPEC-012).
func Subject(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(email)))

	return hex.EncodeToString(sum[:])
}
