package idp_test

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/Haya372/ai-trial/mock-idp/internal/idp"
)

func TestSubject_ReturnsHexSHA256OfLowercasedEmail(t *testing.T) {
	sum := sha256.Sum256([]byte("alice@example.com"))
	want := hex.EncodeToString(sum[:])

	if got := idp.Subject("Alice@Example.COM"); got != want {
		t.Errorf("Subject(%q) = %q, want %q", "Alice@Example.COM", got, want)
	}
}

func TestSubject_DifferentEmails_ReturnDifferentSubjects(t *testing.T) {
	if idp.Subject("alice@example.com") == idp.Subject("bob@example.com") {
		t.Error("Subject returned the same value for different emails")
	}
}
