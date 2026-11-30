package user_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Haya372/ai-trial/backend/domain/user"
)

func TestNewUser_returnsAccessibleFields(t *testing.T) {
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	id := uuid.New()
	u := user.New(id, email, testDisplayName, user.NewPasswordFromHash(testPasswordHash))

	if u.ID() != id {
		t.Errorf("ID() = %v, want %v", u.ID(), id)
	}
	if u.Email() != email {
		t.Errorf("Email() = %v, want %v", u.Email(), email)
	}
	if u.DisplayName() != testDisplayName {
		t.Errorf("DisplayName() = %q, want %q", u.DisplayName(), testDisplayName)
	}
}

func TestUser_ComparePassword_correct(t *testing.T) {
	plain := "SecurePass1!"
	pw, err := user.NewPassword(plain)
	if err != nil {
		t.Fatalf("NewPassword() unexpected error: %v", err)
	}
	loginPw, err := user.NewLoginPassword(plain)
	if err != nil {
		t.Fatalf("NewLoginPassword() unexpected error: %v", err)
	}
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(uuid.New(), email, testDisplayName, pw)

	if err := u.ComparePassword(loginPw); err != nil {
		t.Errorf("ComparePassword() with matching password returned error: %v", err)
	}
}

func TestUser_ComparePassword_wrong(t *testing.T) {
	pw, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	wrongPw, err := user.NewLoginPassword("WrongPass1!")
	if err != nil {
		t.Fatalf("user.NewLoginPassword: %v", err)
	}
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(uuid.New(), email, testDisplayName, pw)

	if err := u.ComparePassword(wrongPw); err == nil {
		t.Error("ComparePassword() with wrong password expected error, got nil")
	}
}

func TestUser_ComparePassword_wrong_returnsErrPasswordMismatch(t *testing.T) {
	pw, err := user.NewPassword("SecurePass1!")
	if err != nil {
		t.Fatalf("user.NewPassword: %v", err)
	}
	wrongPw, err := user.NewLoginPassword("WrongPass1!")
	if err != nil {
		t.Fatalf("user.NewLoginPassword: %v", err)
	}
	email, err := user.NewEmail("test@example.com")
	if err != nil {
		t.Fatalf("user.NewEmail: %v", err)
	}
	u := user.New(uuid.New(), email, testDisplayName, pw)

	err = u.ComparePassword(wrongPw)
	if !errors.Is(err, user.ErrPasswordMismatch) {
		t.Errorf("ComparePassword() wrong password: got %v, want ErrPasswordMismatch", err)
	}
}

func TestUserErrors_areDistinct(t *testing.T) {
	if errors.Is(user.ErrUserNotFound, user.ErrEmailTaken) {
		t.Error("ErrUserNotFound and ErrEmailTaken must be distinct")
	}
}
