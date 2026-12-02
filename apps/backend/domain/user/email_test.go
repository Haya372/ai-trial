package user_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

func TestNewEmail_valid(t *testing.T) {
	cases := []string{
		"user@example.com",
		"user+tag@sub.example.co.jp",
		"a@b.io",
	}
	for _, addr := range cases {
		email, err := user.NewEmail(addr)
		if err != nil {
			t.Errorf("NewEmail(%q) unexpected error: %v", addr, err)
		}
		if string(email) != addr {
			t.Errorf("NewEmail(%q) = %q, want %q", addr, email, addr)
		}
	}
}

func TestNewEmail_invalid(t *testing.T) {
	cases := []string{
		"",
		"notanemail",
		"missing@",
		"@nodomain.com",
		"spaces in@email.com",
	}
	for _, addr := range cases {
		_, err := user.NewEmail(addr)
		if err == nil {
			t.Errorf("NewEmail(%q) expected error, got nil", addr)
		}
	}
}

func TestNewEmail_invalid_ErrorIsErrInvalidEmailAndOmitsTheInput(t *testing.T) {
	const input = "secret-local-part@nodomain"

	_, err := user.NewEmail(input)

	if !errors.Is(err, user.ErrInvalidEmail) {
		t.Errorf("NewEmail(invalid) error = %v, want %v", err, user.ErrInvalidEmail)
	}
	// Callers wrap and log this error, so the input must not appear in it
	// (data-handling-guidelines).
	if err != nil && strings.Contains(err.Error(), "secret-local-part") {
		t.Errorf("error must not contain the input: %v", err)
	}
}
