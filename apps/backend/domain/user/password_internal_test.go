//nolint:testpackage // checks the unexported bcrypt input truncation
package user

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

// bcrypt rejects input over 72 bytes before hashing, so the malformed path
// must truncate to actually pay the bcrypt cost (#240).
func TestBcryptInput_truncatesToBcryptLimit(t *testing.T) {
	got := bcryptInput(strings.Repeat("a", 100))
	if len(got) != bcryptMaxBytes {
		t.Fatalf("len(bcryptInput()) = %d, want %d", len(got), bcryptMaxBytes)
	}
	err := bcrypt.CompareHashAndPassword([]byte(dummyHash), got)
	if errors.Is(err, bcrypt.ErrPasswordTooLong) {
		t.Errorf("bcrypt rejected truncated input as too long")
	}
}

func TestBcryptInput_keepsShortInput(t *testing.T) {
	if got := string(bcryptInput("short")); got != "short" {
		t.Errorf("bcryptInput() = %q, want %q", got, "short")
	}
}
