package user_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

const testLocalAlice = "alice"

func TestDisplayNameFromIdP_trimmedNameFits_returnsName(t *testing.T) {
	got := user.DisplayNameFromIdP("Alice", "alice@example.com")
	if got != "Alice" {
		t.Errorf("got %q, want %q", got, "Alice")
	}
}

func TestDisplayNameFromIdP_name50Runes_returnsName(t *testing.T) {
	name := strings.Repeat("あ", 50)
	got := user.DisplayNameFromIdP(name, "alice@example.com")
	if got != name {
		t.Errorf("got %q, want name of 50 runes", got)
	}
}

func TestDisplayNameFromIdP_name51Runes_returnsLocalPart(t *testing.T) {
	got := user.DisplayNameFromIdP(strings.Repeat("あ", 51), "alice@example.com")
	if got != testLocalAlice {
		t.Errorf("got %q, want %q", got, testLocalAlice)
	}
}

func TestDisplayNameFromIdP_whitespaceOnlyName_returnsLocalPart(t *testing.T) {
	got := user.DisplayNameFromIdP("  \t  ", "alice@example.com")
	if got != testLocalAlice {
		t.Errorf("got %q, want %q", got, testLocalAlice)
	}
}

func TestDisplayNameFromIdP_emptyName_returnsLocalPart(t *testing.T) {
	got := user.DisplayNameFromIdP("", "alice@example.com")
	if got != testLocalAlice {
		t.Errorf("got %q, want %q", got, testLocalAlice)
	}
}

func TestDisplayNameFromIdP_localPartExceeds50_truncatesTo50(t *testing.T) {
	local := strings.Repeat("x", 51)
	email := user.Email(local + "@example.com")
	got := user.DisplayNameFromIdP("", string(email))
	want := strings.Repeat("x", 50)
	if got != want {
		t.Errorf("got %q (len=%d), want 50 chars", got, len([]rune(got)))
	}
}

func TestDisplayNameFromIdP_localPartExactly50_returnsFullLocalPart(t *testing.T) {
	local := strings.Repeat("x", 50)
	email := user.Email(local + "@example.com")
	got := user.DisplayNameFromIdP("", string(email))
	if got != local {
		t.Errorf("got %q, want local part of 50 chars", got)
	}
}

func TestNewDisplayName_valid(t *testing.T) {
	name, err := user.NewDisplayName("hello")
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if name != "hello" {
		t.Errorf("got %q, want %q", name, "hello")
	}
}

func TestNewDisplayName_empty(t *testing.T) {
	_, err := user.NewDisplayName("")
	if err != nil {
		t.Errorf("empty display name should be valid, got: %v", err)
	}
}

func TestNewDisplayName_maxLength(t *testing.T) {
	_, err := user.NewDisplayName(strings.Repeat("a", 50))
	if err != nil {
		t.Errorf("50-char display name should be valid, got: %v", err)
	}
}

func TestNewDisplayName_tooLong(t *testing.T) {
	_, err := user.NewDisplayName(strings.Repeat("a", 51))
	if !errors.Is(err, user.ErrDisplayNameTooLong) {
		t.Errorf("got %v, want ErrDisplayNameTooLong", err)
	}
}
